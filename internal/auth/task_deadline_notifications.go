package auth

import (
	"context"
	"log"
	"time"
)

// RunTaskDeadlineNotifications also checks on startup so today's reminders can catch up.
func (s *Service) RunTaskDeadlineNotifications(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		check, cancel := context.WithTimeout(ctx, 15*time.Second)
		_, err := s.db.Exec(check, `SELECT phara_emit_task_deadline_notifications($1)`, s.now())
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Printf("task deadline notification check failed: %T", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
