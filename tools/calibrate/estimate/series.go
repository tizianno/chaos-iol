// Package estimate holds the statistics behind the calibration tool: weekly
// series, aligned samples, and ridge regression. It does no I/O.
package estimate

import (
	"slices"
	"time"
)

// Point is one dated observation of a series.
type Point struct {
	Date  time.Time
	Value float64
}

// WeekIndex returns the index of the Monday-based week that contains d. The
// index grows by one every week, also across a year boundary, so two weeks are
// consecutive exactly when their indexes differ by one. Week 0 is the week of
// 1970-01-01, a Thursday, which is why the day count is shifted by 3.
func WeekIndex(d time.Time) int {
	const secondsPerDay = 86400
	days := int(d.UTC().Unix() / secondsPerDay)
	return (days + 3) / 7
}

// WeeklyLevels keeps the last observation of each week. The points may come in
// any order.
func WeeklyLevels(points []Point) map[int]float64 {
	sorted := slices.Clone(points)
	slices.SortFunc(sorted, func(a, b Point) int { return a.Date.Compare(b.Date) })
	levels := make(map[int]float64, len(sorted)/5+1)
	for _, p := range sorted {
		levels[WeekIndex(p.Date)] = p.Value
	}
	return levels
}

// Returns turns weekly levels into simple weekly returns, keyed by the week
// they end in. A week is skipped when the week before it is missing, because
// a return across a gap would not be a weekly one, and when the previous level
// is zero.
func Returns(levels map[int]float64) map[int]float64 {
	return derive(levels, func(prev, cur float64) (float64, bool) {
		if prev == 0 {
			return 0, false
		}
		return cur/prev - 1, true
	})
}

// Changes is Returns for a series that is not a price, such as a spread: it
// gives the weekly difference instead of the weekly return.
func Changes(levels map[int]float64) map[int]float64 {
	return derive(levels, func(prev, cur float64) (float64, bool) { return cur - prev, true })
}

func derive(levels map[int]float64, f func(prev, cur float64) (float64, bool)) map[int]float64 {
	out := make(map[int]float64, len(levels))
	for week, cur := range levels {
		prev, ok := levels[week-1]
		if !ok {
			continue
		}
		if v, ok := f(prev, cur); ok {
			out[week] = v
		}
	}
	return out
}

// Align keeps the weeks present in every series. It returns those weeks in
// order, and one row per week with one column per series, so the same week of
// different series always lands in the same row.
func Align(series ...map[int]float64) (weeks []int, rows [][]float64) {
	if len(series) == 0 {
		return nil, nil
	}
	for week := range series[0] {
		inAll := true
		for _, s := range series[1:] {
			if _, ok := s[week]; !ok {
				inAll = false
				break
			}
		}
		if inAll {
			weeks = append(weeks, week)
		}
	}
	slices.Sort(weeks) // map order is random; the sample must not be
	rows = make([][]float64, len(weeks))
	for i, week := range weeks {
		rows[i] = make([]float64, len(series))
		for j, s := range series {
			rows[i][j] = s[week]
		}
	}
	return weeks, rows
}
