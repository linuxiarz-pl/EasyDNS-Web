package telemetry

import "time"

// Long ranges are read and downsampled one UTC day at a time, so that a chart
// of 30 days needs the memory of one. Every bucket length divides a day, so no
// bucket is cut in two.
const chunk = 24 * time.Hour

func eachDay(from, to time.Time, fn func(from, to time.Time) error) error {
	for start := from; start.Before(to); {
		end := start.Truncate(chunk).Add(chunk)
		if end.After(to) {
			end = to
		}
		if err := fn(start, end); err != nil {
			return err
		}
		start = end
	}
	return nil
}

// afterLast is just past the newest sample, also when its clock runs ahead.
func afterLast(w Window, last time.Time) time.Time {
	if last.After(w.To) {
		return last.Add(1)
	}
	return w.To.Add(1)
}

// Window returns the downsampled samples of a chart.
func (h *History) Window(w Window) ([]Sample, error) {
	first, last, ok := h.bounds()
	if !ok {
		return []Sample{}, nil
	}
	from := w.From
	if first.After(from) {
		from = first
	}
	out := []Sample{}
	err := eachDay(from, afterLast(w, last), func(from, to time.Time) error {
		samples, err := h.between(from, to)
		if err != nil {
			return err
		}
		out = append(out, WindowSamples(samples, w)...)
		return nil
	})
	return out, err
}

// FleetWindow fills in the downsampled samples of each server and, when total
// is set, returns their sum. Samples are summed before they are downsampled:
// the other order would lose their alignment in time.
func FleetWindow(nodes []FleetNode, histories []*History, w Window, total bool) []FleetPoint {
	var first, last time.Time
	for i, h := range histories {
		nodes[i].Samples = []Sample{}
		if h == nil {
			continue
		}
		a, b, ok := h.bounds()
		if !ok {
			continue
		}
		if first.IsZero() || a.Before(first) {
			first = a
		}
		if b.After(last) {
			last = b
		}
	}
	if first.IsZero() {
		return nil
	}
	from := w.From
	if first.After(from) {
		from = first
	}
	gridFrom, gridTo := gridAfter(first), gridAfter(last)
	var sum []FleetPoint
	_ = eachDay(from, maxTime(afterLast(w, last), gridTo.Add(1)), func(from, to time.Time) error {
		day := make([]FleetNode, len(nodes))
		for i, h := range histories {
			if h == nil || nodes[i].Samples == nil {
				continue
			}
			samples, err := h.between(from.Add(-fleetMaxAge), to)
			if err != nil {
				nodes[i].Samples, nodes[i].Error = nil, "Cannot read persistent metrics: "+err.Error()
				continue
			}
			day[i].Samples = samples
			nodes[i].Samples = append(nodes[i].Samples, WindowSamples(filterSamples(samples, from), w)...)
		}
		if total {
			start := from.Truncate(fleetStep)
			if start.Before(from) {
				start = start.Add(fleetStep)
			}
			end := to.Add(-1).Truncate(fleetStep)
			points := aggregateBetween(day, maxTime(start, gridFrom), minTime(end, gridTo))
			sum = append(sum, WindowFleet(points, w)...)
		}
		return nil
	})
	return sum
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func filterSamples(samples []Sample, since time.Time) []Sample {
	i := 0
	for i < len(samples) && samples[i].Time.Before(since) {
		i++
	}
	return samples[i:]
}
