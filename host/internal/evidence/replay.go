package evidence

import (
	"errors"
	"fmt"
	"io"
)

// ReadReplay validates the original capture order before reconstructing metrics.
// A recorded collector error must survive replay even if all events arrived.
func ReadReplay(reader io.Reader) (Report, error) {
	const limit = 48 << 20
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return Report{}, err
	}
	if len(data) > limit {
		return Report{}, errors.New("report exceeds 48 MiB")
	}
	var saved Report
	if err := decode(data, &saved); err != nil {
		return Report{}, err
	}
	if err := saved.Manifest.Validate(); err != nil {
		return Report{}, err
	}
	if len(saved.Events) > maxEvents {
		return Report{}, errors.New("too many events in report")
	}
	var previous uint32
	for i, event := range saved.Events {
		if err := event.validate(saved.Manifest.RunID); err != nil {
			return Report{}, fmt.Errorf("event %d: %w", i+1, err)
		}
		if event.Sequence <= previous {
			return Report{}, fmt.Errorf("event %d: sequence must increase", i+1)
		}
		previous = event.Sequence
	}
	report := Analyze(saved.Manifest, saved.Events)
	if !saved.Complete || len(saved.Issues) != 0 || saved.MissingEvents != 0 ||
		saved.DroppedEvents == nil || *saved.DroppedEvents != 0 {
		if report.Complete {
			report = Analyze(saved.Manifest, saved.Events, "saved report indicates an incomplete capture")
		}
	}
	return report, nil
}
