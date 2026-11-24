package model

import "time"

const (
	AwarenessDraft = "draft"
	AwarenessReady = "ready"
)

type AwarenessCampaign struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	ProjectName string    `json:"project_name,omitempty"`
	Name        string    `json:"name"`
	Subject     string    `json:"subject"`
	SenderName  string    `json:"sender_name"`
	Template    string    `json:"template"`
	BaseURL     string    `json:"base_url"`
	Status      string    `json:"status"`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	Targets     int       `json:"targets"`
	Clicked     int       `json:"clicked"`
	Reported    int       `json:"reported"`
}

type AwarenessTarget struct {
	ID         string     `json:"id"`
	CampaignID string     `json:"campaign_id"`
	Email      string     `json:"email"`
	Name       string     `json:"name"`
	Department string     `json:"department"`
	Token      string     `json:"token"`
	Link       string     `json:"link"`
	ClickedAt  *time.Time `json:"clicked_at,omitempty"`
	ReportedAt *time.Time `json:"reported_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type AwarenessEvent struct {
	ID         int64     `json:"id"`
	CampaignID string    `json:"campaign_id"`
	TargetID   string    `json:"target_id"`
	Type       string    `json:"type"`
	IPHash     string    `json:"ip_hash,omitempty"`
	UAHash     string    `json:"ua_hash,omitempty"`
	TS         time.Time `json:"ts"`
}
