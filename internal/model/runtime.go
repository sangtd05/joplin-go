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

func (s *Service) BackgroundTasks() {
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
