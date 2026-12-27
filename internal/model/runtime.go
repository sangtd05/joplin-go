package model

import (
	"log"
	"time"
)

func (s *Service) BootstrapAdmin() error {
	if s.Cfg.AdminPassword == "" || s.Cfg.AuthMode == "opencloud" {
		return nil
	}
	var count int
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := s.CreateUser(s.DB, map[string]any{
		"email":    "admin@localhost",
		"password": s.Cfg.AdminPassword,
		"is_admin": 1,
	})
	if err != nil {
		return err
	}
	log.Printf("Created default admin user admin@localhost")
	return nil
}

const defaultChangeTTL = 180 * 24 * time.Hour

func (s *Service) BackgroundTasks() {
	go s.maintainChanges()
	go s.maintainTotalSizes()
	go s.maintainOrphans()
	ticker := time.NewTicker(30 * time.Second)
	for range ticker.C {
		if err := s.DeleteExpiredSessions(s.DB); err != nil {
			log.Printf("deleteExpiredSessions: %v", err)
		}
		if err := s.DeleteExpiredAuthCodes(s.DB); err != nil {
			log.Printf("deleteExpiredAuthCodes: %v", err)
		}
	}
}

func (s *Service) maintainTotalSizes() {
	run := func() {
		if err := s.UpdateTotalSizes(s.DB); err != nil {
			log.Printf("updateTotalSizes: %v", err)
		}
	}
	run()
	ticker := time.NewTicker(time.Hour)
	for range ticker.C {
		run()
	}
}

func (s *Service) maintainOrphans() {
	run := func() {
		deleted, restored, err := s.ProcessOrphanedItems(s.DB, orphanItemsBatchSize)
		if err != nil {
			log.Printf("processOrphanedItems: %v", err)
			return
		}
		if deleted > 0 || restored > 0 {
			log.Printf("processOrphanedItems: deleted %d, restored %d orphaned items", deleted, restored)
		}
	}
	run()
	ticker := time.NewTicker(24 * time.Hour)
	for range ticker.C {
		run()
	}
}

func (s *Service) maintainChanges() {
	run := func() {
		deleted, err := s.CompressOldChanges(s.DB, nowMs()-defaultChangeTTL.Milliseconds())
		if err != nil {
			log.Printf("compressOldChanges: %v", err)
		} else if deleted > 0 {
			log.Printf("compressOldChanges: deleted %d old changes", deleted)
		}
	}
	run()
	ticker := time.NewTicker(24 * time.Hour)
	for range ticker.C {
		run()
	}
}
