package model

import (
	"database/sql"
	"fmt"
	"joplin-go/internal/apperr"
	"joplin-go/internal/store"
	"strings"
)

const defaultSessionTTL = 12 * 60 * 60 * 1000

func (s *Service) CreateSession(db store.Querier, userID string, applicationID *string) (*Session, error) {
	now := nowMs()
	sess := &Session{ID: uuidgen(), UserID: userID, UpdatedTime: now, CreatedTime: now, ApplicationID: applicationID}
	_, err := db.Exec("INSERT INTO sessions (id, user_id, auth_code, updated_time, created_time, application_id) VALUES (?, ?, ?, ?, ?, ?)",
		sess.ID, sess.UserID, sess.AuthCode, sess.UpdatedTime, sess.CreatedTime, sess.ApplicationID)
	if err != nil {
		return nil, err
	}
	return sess, nil
}

func (s *Service) SessionUser(db store.Querier, sessionID string) (*User, error) {
	var userID string
	err := db.QueryRow("SELECT user_id FROM sessions WHERE id = ?", sessionID).Scan(&userID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.LoadUserByID(db, userID)
}

func (s *Service) AuthenticateApplication(db store.Querier, id, password string) (*Session, error) {
	app, err := loadApplicationByID(db, id)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, apperr.Forbidden(fmt.Sprintf("Could not find application with id: %q", id))
	}
	if !CheckPassword(password, app.Password) {
		return nil, apperr.Forbidden("Invalid application or application password")
	}
	user, err := s.LoadUserByID(db, app.UserID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, apperr.Unprocessable("Login was successful, but user was not found")
	}
	appID := app.ID
	return s.CreateSession(db, user.ID, &appID)
}

func (s *Service) AuthenticateUser(db store.Querier, email, password string) (*Session, error) {
	if !s.Cfg.LocalAuthEnabled {
		return nil, apperr.Forbidden("Invalid email or password")
	}
	if password == "" {
		return nil, apperr.Forbidden("Invalid email or password")
	}
	user, err := s.LoadUserByEmail(db, email)
	if err != nil {
		return nil, err
	}
	if user == nil || user.IsExternal != 0 {
		return nil, apperr.Forbidden("Invalid email or password")
	}
	if !CheckPassword(password, user.Password) {
		return nil, apperr.Forbidden("Invalid email or password")
	}
	return s.CreateSession(db, user.ID, nil)
}

func (s *Service) Authenticate(db store.Querier, emailOrApplicationID, password string) (*Session, error) {
	if isUUID(emailOrApplicationID) {
		return s.AuthenticateApplication(db, emailOrApplicationID, password)
	}
	if s.Cfg.AuthMode == "opencloud" {
		return s.OpenCloudAuth(db, emailOrApplicationID, password)
	}
	return s.AuthenticateUser(db, emailOrApplicationID, password)
}

func (s *Service) UpdateApplicationOnNewLogin(db store.Querier, applicationID, ip string, platform, appType int, version string) error {
	if !isUUID(applicationID) {
		return nil
	}
	_, err := db.Exec("UPDATE applications SET last_access_time = ?, ip = ?, platform = ?, type = ?, version = ? WHERE id = ?",
		nowMs(), ip, platform, appType, version, applicationID)
	return err
}

func loadApplicationByID(db store.Querier, id string) (*Application, error) {
	app := &Application{}
	var password sql.NullString
	var lastAccess sql.NullInt64
	err := db.QueryRow("SELECT id, user_id, password, version, platform, ip, type, updated_time, created_time, last_access_time FROM applications WHERE id = ?", id).
		Scan(&app.ID, &app.UserID, &password, &app.Version, &app.Platform, &app.IP, &app.Type, &app.UpdatedTime, &app.CreatedTime, &lastAccess)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	app.Password = password.String
	app.LastAccessTime = lastAccess.Int64
	return app, nil
}

func (s *Service) CreateAppPassword(db store.Querier, applicationAuthID, ip string) (map[string]any, error) {
	key := "ApplicationAuthId::" + applicationAuthID
	value, ok, err := KVValue(db, key)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.Forbidden("Application not authorized yet.")
	}
	if !isUUID(value) {
		return nil, apperr.Unprocessable(fmt.Sprintf("Application Auth Id has already been used, go back to the Joplin application to finish the login process: %s", applicationAuthID))
	}
	app, err := loadApplicationByID(db, value)
	if err != nil {
		return nil, err
	}
	if app == nil || app.Password != "" {
		return map[string]any{"status": "unfinished", "message": "Application not found from Application Auth Id."}, nil
	}
	password := randString(22)
	hashed, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	appIP := ip
	if appIP == "" {
		appIP = "0.0.0.0"
	}
	if _, err := db.Exec("UPDATE applications SET password = ?, ip = ? WHERE id = ?", hashed, appIP, app.ID); err != nil {
		return nil, err
	}
	if err := KVDelete(db, key); err != nil {
		return nil, err
	}
	return map[string]any{"id": app.ID, "password": password, "status": "finished"}, nil
}

func (s *Service) DeleteExpiredSessions(db store.Querier) error {
	cutoff := nowMs() - defaultSessionTTL
	_, err := db.Exec("DELETE FROM sessions WHERE created_time < ?", cutoff)
	return err
}

func (s *Service) DeleteExpiredAuthCodes(db store.Querier) error {
	_, err := db.Exec("UPDATE users SET sso_auth_code = '', sso_auth_code_expire_at = 0 WHERE sso_auth_code_expire_at < ? AND sso_auth_code <> ''", nowMs())
	return err
}

func (s *Service) AuthCodeLogin(db store.Querier, code string) (*Session, error) {
	user, err := scanUser(db.QueryRow("SELECT "+userColumns+" FROM users WHERE sso_auth_code = ?", code))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	valid := user.SsoAuthCodeExpireAt > nowMs()
	if _, err := db.Exec("UPDATE users SET sso_auth_code = '', sso_auth_code_expire_at = 0 WHERE id = ?", user.ID); err != nil {
		return nil, err
	}
	if !valid {
		return nil, nil
	}
	return s.CreateSession(db, user.ID, nil)
}

func IsApplicationID(id string) bool { return isUUID(id) }

func (s *Service) sqLikeEscape(v string) string {
	return strings.ReplaceAll(strings.ReplaceAll(v, "\\", "\\\\"), "'", "''")
}
