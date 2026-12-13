package model

// MonitoringID is the _id of the monitoring settings in SettingsCollection.
const MonitoringID = "monitoring"

// Monitoring is what an admin set for the monitoring port and OpenTelemetry
// (design 8.2 and 8.4).
type Monitoring struct {
	ID         string `bson:"_id"`
	PageOn     bool   `bson:"page_on"`
	MetricsOn  bool   `bson:"metrics_on"`                       // GET /metrics, for Prometheus
	PasswordOf []byte `bson:"password_hash,omitempty" json:"-"` // SHA-256
	OTel       OTel   `bson:"otel"`
}

// OTel is the collector that data is sent to.
type OTel struct {
	On            bool   `bson:"on"`
	Endpoint      string `bson:"endpoint"`
	Headers       []byte `bson:"headers,omitempty" json:"-"` // sealed; "Name: value" lines
	Metrics       bool   `bson:"metrics"`
	Traces        bool   `bson:"traces"`
	SamplePercent int    `bson:"sample_percent"`
}
