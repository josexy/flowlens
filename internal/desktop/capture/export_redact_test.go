package capture

import (
	"slices"
	"strings"
	"testing"

	"github.com/josexy/flowlens/internal/desktop/logic"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

// saveRedactHAR stands in for a saved settings change.
func (f *fixture) saveRedactHAR(on bool) { f.data.Settings.Current.ExportConfig.RedactHAR = on }

func TestHARExportReadsTheSavedSettingWhenItStarts(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"))
	exporter := f.workspace.exporter

	// The setting is saved on while the save dialog of an export that
	// started with it off is open.
	gate := make(chan struct{})
	pick := exporter.Host.PickSavePath
	exporter.Host.PickSavePath = func(filename, filter, extension string) (string, error) {
		<-gate
		return pick(filename, filter, extension)
	}
	if !exporter.Export(logic.ExportHAR, ExportOptions{IDs: []uint64{1}}) {
		t.Fatal("export refused")
	}
	f.saveRedactHAR(true)
	close(gate)
	f.settle()
	if !slices.Equal(f.harRedact, []bool{false}) {
		t.Fatalf("redact = %v, want the value when the export started", f.harRedact)
	}
	f.requireText(locales.HarExportSuccess("1", "0", "0"))

	// The next export follows the saved value.
	exporter.Export(logic.ExportHAR, ExportOptions{IDs: []uint64{1}})
	f.settle()
	if !slices.Equal(f.harRedact, []bool{false, true}) {
		t.Fatalf("redact = %v", f.harRedact)
	}
	f.requireText(locales.HarExportSuccessRedacted("1", "0", "0"))
}

func TestUnsavedRedactionDoesNotAffectHARExport(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"))
	f.data.Settings.BeginEdit()
	f.data.Settings.Draft.ExportConfig.RedactHAR = true
	f.data.Settings.SyncDirty()
	f.workspace.exporter.Export(logic.ExportHAR, ExportOptions{})
	f.settle()
	if !slices.Equal(f.harRedact, []bool{false}) || !f.data.Settings.Dirty() {
		t.Fatalf("redact = %v, dirty = %t", f.harRedact, f.data.Settings.Dirty())
	}
}

func TestHARRedactionReachesCaptureAndHistoryExports(t *testing.T) {
	f := newHistoryFixture(t)
	f.saveRedactHAR(true)
	f.workspace.exporter.Export(logic.ExportHAR, ExportOptions{})
	f.settle()
	f.workspace.exporter.Export(logic.ExportHAR, ExportOptions{HistoryKey: "k1", IDs: []uint64{11}})
	f.settle()
	if !slices.Equal(f.exported, []string{"har:/tmp/x.har:[]", "history-har:k1:/tmp/x.har"}) || !slices.Equal(f.harRedact, []bool{true, true}) {
		t.Fatalf("exported = %v, redact = %v", f.exported, f.harRedact)
	}
}

func TestOtherExportsNeverReadHARRedaction(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"), entry(2, "b.test"))
	f.saveRedactHAR(true)
	reads := 0
	exporter := f.workspace.exporter
	redact := exporter.RedactHAR
	exporter.RedactHAR = func() bool {
		reads++
		return redact()
	}
	for _, format := range []logic.TrafficExportFormat{logic.ExportCSV, logic.ExportRequest, logic.ExportRequestHeaders, logic.ExportResponseBody, logic.ExportRequestResponse} {
		exporter.Export(format, ExportOptions{IDs: []uint64{1, 2}})
		f.settle()
	}
	if reads != 0 || len(f.harRedact) != 0 || len(f.exported) != 5 {
		t.Fatalf("reads = %d, redact = %v, exported = %v", reads, f.harRedact, f.exported)
	}
	exporter.Export(logic.ExportHAR, ExportOptions{IDs: []uint64{1, 2}})
	f.settle()
	if reads != 1 || !slices.Equal(f.harRedact, []bool{true}) {
		t.Fatalf("reads = %d, redact = %v", reads, f.harRedact)
	}
}

func TestRedactedHARNoticeKeepsTheWarningRule(t *testing.T) {
	for _, result := range []proxyservice.HARWriteResult{
		{Exported: 3},
		{Exported: 0},
		{Exported: 2, Skipped: 1},
		{Exported: 2, MissingBodies: 1},
	} {
		plain, plainWarn := harExportNotice(result)
		result.Redacted = true
		redacted, warn := harExportNotice(result)
		if warn != plainWarn {
			t.Fatalf("%+v: warning %t, unredacted %t", result, warn, plainWarn)
		}
		if plain == redacted || !strings.HasPrefix(redacted, strings.TrimSuffix(plain, ".")) || !strings.Contains(redacted, "redacted") {
			t.Fatalf("%+v: %q / %q", result, plain, redacted)
		}
	}
	if _, warn := harExportNotice(proxyservice.HARWriteResult{Exported: 1, Redacted: true}); warn {
		t.Fatal("a complete redacted export is a warning")
	}
}
