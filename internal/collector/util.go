package collector

import "github.com/prometheus/client_golang/prometheus"

// newGauge is a small helper to build a gauge descriptor in the exporter
// namespace with the given subsystem, name, help and variable labels.
func newGauge(subsystem, name, help string, labels []string) *prometheus.Desc {
	return prometheus.NewDesc(
		prometheus.BuildFQName(namespace, subsystem, name),
		help, labels, nil,
	)
}

// derefU64 returns the pointed-to value, or 0 when the pointer is nil.
func derefU64(p *uint64) float64 {
	if p == nil {
		return 0
	}
	return float64(*p)
}

// derefI64 returns the pointed-to value, or 0 when the pointer is nil.
func derefI64(p *int64) float64 {
	if p == nil {
		return 0
	}
	return float64(*p)
}

// derefQuotaLimit returns the quota limit as float64, normalizing any negative
// value (such as Ceph's occasional -1024 from max_size_kb=-1) to -1 (unlimited).
func derefQuotaLimit(p *int64) float64 {
	if p == nil {
		return 0
	}
	if *p < 0 {
		return -1
	}
	return float64(*p)
}

// derefInt returns the pointed-to value, or 0 when the pointer is nil.
func derefInt(p *int) float64 {
	if p == nil {
		return 0
	}
	return float64(*p)
}

// boolToFloat maps a *bool to 1/0, treating nil as false.
func boolToFloat(p *bool) float64 {
	if p != nil && *p {
		return 1
	}
	return 0
}

// b2f maps a bool to 1/0.
func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
