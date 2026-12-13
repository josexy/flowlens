package capture

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	historyservice "github.com/josexy/flowlens/internal/services/history_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

const jobExport = "capture:export"

// ExportHost is what exporting needs from the application.
type ExportHost struct {
	Generation       func() uint64
	ExportLive       func(context.Context, proxyservice.TrafficExportRequest) (proxyservice.TrafficExportResult, error)
	ExportHistory    func(context.Context, historyservice.TrafficExportRequest) (proxyservice.TrafficExportResult, error)
	ExportLiveHAR    func(proxyservice.HARExportRequest) (proxyservice.HARWriteResult, error)
	ExportHistoryHAR func(historyservice.HARExportRequest) (proxyservice.HARWriteResult, error)
	// PickSavePath asks for a file; empty means canceled.
	PickSavePath func(filename, filterName, extension string) (string, error)
	// PickDirectory asks for a directory; empty means canceled.
	PickDirectory func(title string) (string, error)
}

// ExportOptions selects all entries only for nil IDs. An empty selection is invalid.
type ExportOptions struct {
	HistoryKey   string
	IDs          []uint64
	Entry        *logic.TrafficEntry
	FilenameHint string
}

// Exporter writes traffic to files, one export at a time.
type Exporter struct {
	Host     ExportHost
	Runtime  store.Runtime
	Notifier *widgets.Notifier
	// RedactHAR reports whether HAR exports redact sensitive values. Export
	// reads it on the main thread when the export starts.
	RedactHAR func() bool
	busy      *ui.Signal[bool]
	now       func() time.Time
}

func (e *Exporter) Busy() bool {
	if e.busy == nil {
		e.busy = ui.NewSignal(false)
	}
	return e.busy.Get()
}

func uniqueIDs(ids []uint64) []uint64 {
	seen := make(map[uint64]bool, len(ids))
	unique := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return unique
}

func (e *Exporter) timeNow() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

type exportOutcome struct {
	result  proxyservice.TrafficExportResult
	har     proxyservice.HARWriteResult
	isHAR   bool
	stopped bool
}

// Export asks where to write and writes in the background.
func (e *Exporter) Export(format logic.TrafficExportFormat, options ExportOptions) bool {
	if e.Busy() || (options.IDs != nil && len(options.IDs) == 0) {
		return false
	}
	if options.IDs != nil {
		options.IDs = uniqueIDs(options.IDs)
	}
	// A setting saved while the export runs does not change it.
	redact := format == logic.ExportHAR && e.RedactHAR != nil && e.RedactHAR()
	e.busy.Set(true)
	// Resolve labels and the suggested path on the owner thread. The
	// generation read takes a service lifecycle lock and stays off it.
	work := exportWork{ExportHost: e.Host, ExportOptions: options, format: format, redact: redact}
	work.filename = logic.MakeHARFilename(options.FilenameHint, e.timeNow())
	switch {
	case format == logic.ExportHAR:
		work.label, work.extension = locales.HarExportFileFilter(), ".har"
	case format != logic.ExportCSV && len(options.IDs) != 1:
		work.label, work.directory = locales.TrafficExportChooseDirectory(), true
	default:
		work.extension = logic.TrafficExportExtension(format, options.Entry)
		work.label = exportFormatLabel(format)
		work.filename = strings.TrimSuffix(work.filename, ".har") + "-" + string(format) + work.extension
	}
	work.Entry = nil
	runtime.Run(e.Runtime.Jobs, jobExport, work.run, e.finish)
	return true
}

type exportWork struct {
	ExportHost
	ExportOptions
	format                     logic.TrafficExportFormat
	filename, label, extension string
	directory, redact          bool
}

func (w exportWork) run(ctx context.Context) (exportOutcome, error) {
	out := exportOutcome{isHAR: w.format == logic.ExportHAR}
	var generation *uint64
	if w.HistoryKey == "" {
		value := w.Generation()
		generation = &value
	}
	var path string
	var err error
	if w.directory {
		path, err = w.PickDirectory(w.label)
	} else {
		path, err = w.PickSavePath(w.filename, w.label, w.extension)
	}
	if err != nil {
		return out, err
	}
	path = strings.TrimSpace(path)
	if path == "" || ctx.Err() != nil {
		out.stopped = true
		return out, nil
	}
	// Reject the obsolete target before invoking a writer. The service
	// checks again under its lock to cover a reset after this point.
	if generation != nil && *generation != w.Generation() {
		return out, errors.New("export: capture changed")
	}
	if out.isHAR {
		path = logic.EnsureHARExtension(path)
		if w.HistoryKey != "" {
			out.har, err = w.ExportHistoryHAR(historyservice.HARExportRequest{Key: w.HistoryKey, Path: path, TrafficIDs: w.IDs, Redact: w.redact})
		} else {
			out.har, err = w.ExportLiveHAR(proxyservice.HARExportRequest{Path: path, TrafficIDs: w.IDs, CaptureGeneration: generation, Redact: w.redact})
		}
		return out, err
	}
	target := "file"
	if w.directory {
		target = "directory"
	} else {
		path = logic.EnsureFileExtension(path, w.extension)
	}
	kind := proxyservice.TrafficExportKind(w.format)
	if w.HistoryKey != "" {
		out.result, err = w.ExportHistory(ctx, historyservice.TrafficExportRequest{Key: w.HistoryKey, Kind: kind, Path: path, TargetType: target, TrafficIDs: w.IDs})
	} else {
		out.result, err = w.ExportLive(ctx, proxyservice.TrafficExportRequest{Kind: kind, Path: path, TargetType: target, TrafficIDs: w.IDs, CaptureGeneration: generation})
	}
	return out, err
}

func (e *Exporter) finish(outcome exportOutcome, err error) {
	e.busy.Set(false)
	switch {
	case err != nil && outcome.isHAR:
		e.Notifier.Error(locales.HarExportFailed(err.Error()))
	case err != nil:
		e.Notifier.Error(locales.TrafficExportFailed(err.Error()))
	case outcome.stopped:
	case outcome.isHAR:
		message, warn := harExportNotice(outcome.har)
		if warn {
			e.Notifier.Warning(message)
			return
		}
		e.Notifier.Success(message)
	default:
		message := locales.TrafficExportResult(strconv.Itoa(outcome.result.Exported), strconv.Itoa(outcome.result.Skipped))
		if outcome.result.Exported == 0 || outcome.result.Skipped > 0 || outcome.result.HeadersDegraded {
			e.Notifier.Warning(message)
			return
		}
		e.Notifier.Success(message)
	}
}

// harExportNotice returns the message for a finished HAR export and whether
// it is a warning. Redaction changes the message, not the severity.
func harExportNotice(result proxyservice.HARWriteResult) (string, bool) {
	exported, missing, skipped := strconv.Itoa(result.Exported), strconv.Itoa(result.MissingBodies), strconv.Itoa(result.Skipped)
	message := locales.HarExportSuccess(exported, missing, skipped)
	if result.Redacted {
		message = locales.HarExportSuccessRedacted(exported, missing, skipped)
	}
	return message, result.Exported == 0 || result.Skipped > 0 || result.MissingBodies > 0
}

func exportFormatLabel(format logic.TrafficExportFormat) string {
	switch format {
	case logic.ExportRequest:
		return locales.TrafficExportFormatsRequest()
	case logic.ExportRequestHeaders:
		return locales.TrafficExportFormatsRequestHeaders()
	case logic.ExportRequestBody:
		return locales.TrafficExportFormatsRequestBody()
	case logic.ExportResponse:
		return locales.TrafficExportFormatsResponse()
	case logic.ExportResponseHeaders:
		return locales.TrafficExportFormatsResponseHeaders()
	case logic.ExportResponseBody:
		return locales.TrafficExportFormatsResponseBody()
	case logic.ExportRequestResponse:
		return locales.TrafficExportFormatsRequestResponse()
	case logic.ExportHAR:
		return locales.TrafficExportFormatsHar()
	default:
		return locales.TrafficExportFormatsCsv()
	}
}
