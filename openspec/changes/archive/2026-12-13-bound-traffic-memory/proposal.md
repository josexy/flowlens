## Why
Canceled uploads can strand decoders. Hidden views and stalled reads accumulate data, and an unreadable message can prevent unrelated completed traffic from spilling.

## What Changes
Bound the lifetime of captured streams, previews and obsolete reads. Reduce repeated allocation during inspection and release large discarded sessions promptly. Keep complete action inputs and existing HBIN files compatible.

## Capabilities
### Modified Capabilities
- `traffic-capture` — producer cleanup and spill progress.
- `traffic-inspection` — visible demand, bounded recovery, message and export memory.
- `traffic-history` — compact browsing and release.

## Impact
Proxy, history and desktop owners change in place. Verify with cancellation, memory, round-trip and mounted-view tests.
