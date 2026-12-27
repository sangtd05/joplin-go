package model

import (
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"joplin-go/internal/apperr"
	"joplin-go/internal/store"
)

func (s *Service) OpenCloudAuth(db store.Querier, username, password string) (*Session, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, apperr.Forbidden("Invalid email or password")
	}
	ok, err := s.verifyOpenCloudCredentials(username, password)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.Forbidden("Invalid email or password")
	}
	user, err := s.findOrProvisionOpenCloudUser(db, username)
	if err != nil {
		return nil, err
	}
	if !user.IsEnabled() {
		return nil, apperr.Forbidden(fmt.Sprintf("This account is disabled. Please login to %s for more information.", s.Cfg.BaseURL))
	}
	return s.CreateSession(db, user.ID, nil)
}

func (s *Service) verifyOpenCloudCredentials(username, password string) (bool, error) {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: s.Cfg.OpenCloudInsecure},
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport}

	paths := []string{
		"/remote.php/dav/files/" + url.PathEscape(username) + "/",
		"/webdav/",
	}
	notFound := 0
	for _, p := range paths {
		req, err := http.NewRequest("PROPFIND", s.Cfg.OpenCloudURL+p, nil)
		if err != nil {
			return false, apperr.New(http.StatusServiceUnavailable, "Authentication service unavailable")
		}
		req.SetBasicAuth(username, password)
		req.Header.Set("Depth", "0")
		resp, err := client.Do(req)
		if err != nil {
			return false, apperr.New(http.StatusServiceUnavailable, "Authentication service unavailable")
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			return true, nil
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return false, nil
		case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
			notFound++
			continue
		default:
			return false, apperr.New(http.StatusServiceUnavailable, "Authentication service unavailable")
		}
	}
	if notFound == len(paths) {
		return false, apperr.New(http.StatusServiceUnavailable, "Authentication service unavailable")
	}
	return false, nil
}

func (s *Service) findOrProvisionOpenCloudUser(db store.Querier, identifier string) (*User, error) {
	lookupKey := "ocUser::" + strings.ToLower(identifier)
	if userID, ok, err := KVValue(db, lookupKey); err != nil {
		return nil, err
	} else if ok && userID != "" {
		user, err := s.LoadUserByID(db, userID)
		if err != nil {
			return nil, err
		}
		if user != nil {
			return s.ensureOpenCloudAdmin(db, user)
		}
	}

	email := identifier
	if !strings.Contains(email, "@") {
		email = identifier + "@opencloud.local"
	}
	user, err := s.LoadUserByEmail(db, email)
	if err != nil {
		return nil, err
	}
	if user == nil {
		isAdmin := 0
		if s.isOpenCloudAdmin(identifier) || s.isOpenCloudAdmin(email) {
			isAdmin = 1
		}
		password := uuidgen()
		user, err = s.CreateUser(db, map[string]any{
			"email":             email,
			"password":          password,
			"full_name":         identifier,
			"is_admin":          isAdmin,
			"is_external":       1,
			"email_confirmed":   1,
			"must_set_password": 0,
		})
		if err != nil {
			return nil, err
		}
	}
	if err := KVSet(db, lookupKey, user.ID); err != nil {
		return nil, err
	}
	return s.ensureOpenCloudAdmin(db, user)
}

func (s *Service) isOpenCloudAdmin(identifier string) bool {
	lower := strings.ToLower(identifier)
	for _, e := range s.Cfg.AdminEmails {
		if e == lower {
			return true
		}
	}
	return false
}

func (s *Service) ensureOpenCloudAdmin(db store.Querier, user *User) (*User, error) {
	if user.IsAdmin == 1 {
		return user, nil
	}
	if !s.isOpenCloudAdmin(user.Email) {
		return user, nil
	}
	if _, err := db.Exec("UPDATE users SET is_admin = 1, updated_time = ? WHERE id = ?", nowMs(), user.ID); err != nil {
		return nil, err
	}
	user.IsAdmin = 1
	return user, nil
}
