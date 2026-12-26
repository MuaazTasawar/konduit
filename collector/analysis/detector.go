// Package analysis detects error-rate anomalies and explains them.
package analysis

import (
	"math"
	"time"

	"github.com/MuaazTasawar/konduit/collector/config"
)

type event int

const (
	eventNone event = iota
	eventOpened
	eventResolved
)

// calmSamples is how many normal samples in a row end an incident.
const calmSamples = 2

type score struct{ mean, stddev, z float64 }

// series is the detection state of one service and metric. Samples from an
// incident never enter the baseline, so a spike cannot hide the next one.
type series struct {
	baseline      []float64
	active        bool
	calm          int
	activeSamples int
	cooldownUntil time.Time
}

// step feeds one sample through the detector.
func (s *series) step(value float64, at time.Time, cfg config.Anomaly) (event, score) {
	sc := evaluate(s.baseline, value, cfg)
	anomalous := len(s.baseline) >= cfg.MinSamples && sc.z > cfg.ZScoreThreshold

	if s.active {
		if anomalous {
			s.calm = 0
			s.activeSamples++
			if s.activeSamples < cfg.WindowSize {
				return eventNone, sc
			}
			// The "spike" has outlasted a whole window: it is the new normal.
			*s = series{baseline: []float64{value}}
			return eventResolved, sc
		}
		s.push(value, cfg.WindowSize)
		s.calm++
		if s.calm < calmSamples {
			return eventNone, sc
		}
		s.active, s.cooldownUntil = false, at.Add(cfg.Cooldown)
		return eventResolved, sc
	}

	if !anomalous {
		s.push(value, cfg.WindowSize)
		return eventNone, sc
	}
	if at.Before(s.cooldownUntil) {
		return eventNone, sc
	}
	s.active, s.calm, s.activeSamples = true, 0, 1
	return eventOpened, sc
}

func (s *series) push(v float64, size int) {
	s.baseline = append(s.baseline, v)
	if extra := len(s.baseline) - size; extra > 0 {
		s.baseline = append(s.baseline[:0], s.baseline[extra:]...)
	}
}

// evaluate scores value against a baseline that does not include it. The
// standard deviation has a floor so that a value must also exceed the mean by
// MinDelta; otherwise a flat baseline would make any wobble look infinite.
func evaluate(baseline []float64, value float64, cfg config.Anomaly) score {
	if len(baseline) == 0 {
		return score{}
	}
	n := float64(len(baseline))
	var sum float64
	for _, v := range baseline {
		sum += v
	}
	mean := sum / n
	var variance float64
	for _, v := range baseline {
		variance += (v - mean) * (v - mean)
	}
	stddev := math.Sqrt(variance / n)
	floor := cfg.MinDelta / cfg.ZScoreThreshold
	return score{mean: mean, stddev: stddev, z: (value - mean) / math.Max(stddev, floor)}
}
