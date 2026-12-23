package domain

import "time"

// ResourceBackup is a durable record of a resource data backup, keyed by the
// operation that produced it. The artifact itself lives in the runtime state
// directory; this row makes it addressable (list/get/delete) via the API.
type ResourceBackup struct {
	UID          string    `json:"uid"`
	TenantUID    string    `json:"tenantUid"`
	ProjectUID   string    `json:"projectUid"`
	ResourceUID  string    `json:"resourceUid"`
	OperationUID string    `json:"operationUid"`
	Path         string    `json:"path"`
	SizeBytes    int64     `json:"sizeBytes"`
	CreatedAt    time.Time `json:"createdAt"`
}
