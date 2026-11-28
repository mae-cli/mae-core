package node

type HealthStatus string

const (
	HealthHealthy   HealthStatus = "healthy"
	HealthDegraded  HealthStatus = "degraded"
	HealthUnhealthy HealthStatus = "unhealthy"
)

type NodeHealth struct {
	NodeID   string
	Status   HealthStatus
	Snapshot *Snapshot // optional
}
