package models

import "time"

type Document struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	UserID     uint      `gorm:"not null;index" json:"user_id"`
	Filename   string    `gorm:"size:255" json:"filename"`
	URL        string    `gorm:"type:text;not null" json:"url"`
	Status     string    `gorm:"size:20;default:pending" json:"status"` // pending, processing, completed, failed
	ChunkCount int       `gorm:"default:0" json:"chunk_count"`
	Error      string    `gorm:"type:text" json:"error,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}
