package models

import "time"

// Hypothesis states of an anomaly.
const (
	HypothesisPending  = "pending"  // analysis is still running
	HypothesisReady    = "ready"    // written by the AI model
	HypothesisFallback = "fallback" // rule-based summary: AI disabled or failed
)

type Anomaly struct {
	AnomalyID        string     `json:"anomaly_id"`
	ServiceName      string     `json:"service_name"`
	MetricName       string     `json:"metric_name"`
	DetectedAt       time.Time  `json:"detected_at"`
	ResolvedAt       *time.Time `json:"resolved_at"`
	CurrentValue     float64    `json:"current_value"`
	BaselineMean     float64    `json:"baseline_mean"`
	BaselineStddev   float64    `json:"baseline_stddev"`
	ZScore           float64    `json:"z_score"`
	Hypothesis       string     `json:"hypothesis"`
	HypothesisStatus string     `json:"hypothesis_status"`
	Model            string     `json:"model"`
}
