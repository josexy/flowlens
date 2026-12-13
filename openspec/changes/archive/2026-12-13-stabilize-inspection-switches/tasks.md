## 1. Inspection switching

- [x] 1.1 Lay out Hex before first paint and stabilize CodeView. Check first frames, sizing and streaming thresholds.
- [x] 1.2 Coordinate live and history selection, body reads and visible preparation. Test rapid replacement, deadlines, retained actions and disposal.
- [x] 1.3 Reuse bounded HTTP image previews and test replacement and closure.

## 2. Verification

- [x] 2.1 Update affected docs and run `CGO_ENABLED=0 go test -tags=mygo_nowebview ./internal/desktop/store ./internal/desktop/inspect ./internal/desktop/capture ./internal/desktop/editor ./internal/desktop/widgets ./internal/desktop/logic`, `task vet:ui` and the frame probes. Inspect light and dark renders.
- [x] 2.2 Compare the implementation and evidence with the spec. Run `git diff --check` and `openspec validate stabilize-inspection-switches --strict --no-interactive`.

## Verification evidence

Windows, Go 1.27.4, MyGo 1.0.0-beta.12, 2026-12-13.

- The six desktop packages passed with `-count=1`. `task verify` passed formatting, lint, MyGo UI vet, localization checks and the full Go suite.
- With cgo enabled, `go test -race -tags=mygo_nowebview -count=1 ./internal/desktop/store ./internal/desktop/inspect ./internal/desktop/capture ./internal/desktop/editor ./internal/desktop/widgets -run 'TestLiveDetailHandoff|TestLivePayloadSwitch|TestTransitionWaitsForBoth|TestDetailSwitchReuses|TestWorkspaceRestores|TestSuspendedPreview|TestStreamingTextKeeps|TestHexFirstPaint|TestSSECompletesQueuedChunk|TestHistoryTransition|TestRetainedStreamReplaces|TestSwitchDuringInitial'` passed.
- Rendered inspection, capture and editor fixtures using `FLOWLENS_RENDER_DIR`. Reviewed light and dark results. The Hex test checks placed text in the first and last full rows as well as successive frame pixels. Existing 500 MiB, selection and context menu tests passed.
- Ran the supplied PowerShell overlay with `go test -tags=mygo_nowebview -p=2 -overlay <overlay> -count=1 -run '^TestPaneProbe' -v ./internal/desktop/capture ./internal/desktop/editor ./internal/desktop/inspect ./internal/desktop/breakpointwindow` before and after the change. All 64 cases ran. Identical content had zero changed pixels at the affected fast-switch frames, including the former 19,763-pixel change in history Hex. The two request Raw fixtures still changed their actual paths. Slow initial SSE parsing kept the loading indicator through the body delivery.
- Separate tests exercised different records and image sizes, superseded deliveries, disposal, timeout during preparation, simultaneous request and response jobs, and SSE appends. The measurements use a MyGo tester with simulated data. They do not measure native GPU presentation or production disk latency.
