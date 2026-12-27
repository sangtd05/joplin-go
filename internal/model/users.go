package model

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"joplin-go/internal/apperr"
	"joplin-go/internal/store"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), 10)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func CheckPassword(password, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func IsHashedPassword(password string) bool {
	return strings.HasPrefix(password, "$2a$10") || strings.HasPrefix(password, "$2b$10") || strings.HasPrefix(password, "$2y$10")
}

func FormatUserEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func (s *Service) LoadUserByID(db store.Querier, id string) (*User, error) {
	u, err := scanUser(db.QueryRow("SELECT "+userColumns+" FROM users WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *Service) LoadUserByEmail(db store.Querier, email string) (*User, error) {
	u, err := scanUser(db.QueryRow("SELECT "+userColumns+" FROM users WHERE email = ?", FormatUserEmail(email)))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *Service) LoadUsersByIDs(db store.Querier, ids []string) ([]*User, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := db.Query("SELECT "+userColumns+" FROM users WHERE id IN ("+store.Placeholders(len(ids))+")", store.StringArgs(ids)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Service) ListUsers(db store.Querier) ([]map[string]any, error) {
	rows, err := db.Query("SELECT id, email, full_name, account_type, created_time, updated_time FROM users")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, email, fullName string
		var accountType int
		var created, updated int64
		if err := rows.Scan(&id, &email, &fullName, &accountType, &created, &updated); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id": id, "email": email, "full_name": fullName, "account_type": accountType,
			"created_time": created, "updated_time": updated,
		})
	}
	return out, rows.Err()
}

func userApiOutput(u *User) map[string]any {
	return map[string]any{
		"id":           u.ID,
		"email":        u.Email,
		"full_name":    u.FullName,
		"account_type": u.AccountType,
		"created_time": u.CreatedTime,
		"updated_time": u.UpdatedTime,
	}
}

var userApiInputFields = []string{
	"email", "password", "is_admin", "full_name", "max_item_size", "max_total_item_size",
	"can_share_folder", "can_receive_folder", "can_upload", "account_type", "must_set_password",
	"is_external", "sso_auth_code", "sso_auth_code_expire_at",
}

func ValidateEmailAddress(email string) error {
	if email == "" {
		return apperr.Unprocessable("email must be set")
	}
	if !strings.Contains(email, "@") {
		return apperr.Unprocessable(fmt.Sprintf("Should include @ in email address, email: %s", email))
	}
	if len(email) > 254 {
		return apperr.Unprocessable("Please enter an email address between 0 and 254 characters")
	}
	parts := strings.Split(email, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return apperr.Unprocessable(fmt.Sprintf("Invalid email: %s", email))
	}
	return nil
}

func IsValidEmailRecipient(email string) bool {
	if email == "" || len(email) > 254 {
		return false
	}
	if strings.ContainsAny(email, " \t\r\n,;<>\"()") {
		return false
	}
	parts := strings.Split(email, "@")
	return len(parts) == 2 && parts[0] != "" && parts[1] != ""
}

func (s *Service) CreateUser(db store.Querier, input map[string]any) (*User, error) {
	u := &User{
		AccountType: 0,
		CanUpload:   1,
	}
	if v, ok := input["email"]; ok {
		u.Email = FormatUserEmail(valueToString(v))
	}
	if v, ok := input["full_name"]; ok {
		u.FullName = valueToString(v)
	}
	if v, ok := input["password"]; ok {
		u.Password = valueToString(v)
	}
	if v, ok := input["is_admin"]; ok {
		u.IsAdmin = toInt(v)
	}
	if v, ok := input["account_type"]; ok {
		u.AccountType = toInt(v)
	}
	if v, ok := input["can_upload"]; ok {
		u.CanUpload = toInt(v)
	}
	if v, ok := input["must_set_password"]; ok {
		u.MustSetPassword = toInt(v)
	}
	if v, ok := input["is_external"]; ok {
		u.IsExternal = toInt(v)
	}
	if v, ok := input["email_confirmed"]; ok {
		u.EmailConfirmed = toInt(v)
	}
	if v, ok := input["max_item_size"]; ok && v != nil {
		n := toInt64(v)
		u.MaxItemSize = &n
	}
	if v, ok := input["max_total_item_size"]; ok && v != nil {
		n := toInt64(v)
		u.MaxTotalItemSize = &n
	}
	if v, ok := input["can_share_folder"]; ok && v != nil {
		n := toInt(v)
		u.CanShareFolder = &n
	}
	if v, ok := input["can_receive_folder"]; ok && v != nil {
		n := toInt(v)
		u.CanReceiveFolder = &n
	}
	if v, ok := input["can_share_note"]; ok && v != nil {
		n := toInt(v)
		u.CanShareNote = &n
	}
	if v, ok := input["sso_auth_code"]; ok {
		u.SsoAuthCode = valueToString(v)
	}
	if v, ok := input["sso_auth_code_expire_at"]; ok {
		u.SsoAuthCodeExpireAt = toInt64(v)
	}

	if err := ValidateEmailAddress(u.Email); err != nil {
		return nil, err
	}
	if len(u.FullName) > 256 {
		return nil, apperr.Unprocessable("Full name must be at most 256 characters")
	}
	if u.Password == "" && u.MustSetPassword == 0 {
		return nil, apperr.Unprocessable("password must be set")
	}
	if len(u.Password) > 256 {
		return nil, apperr.Unprocessable("The password cannot be longer than 256 characters")
	}
	existing, err := s.LoadUserByEmail(db, u.Email)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, apperr.Unprocessable(fmt.Sprintf("there is already a user with this email: %s", u.Email))
	}
	if u.Password != "" && !IsHashedPassword(u.Password) {
		h, err := HashPassword(u.Password)
		if err != nil {
			return nil, err
		}
		u.Password = h
	}

	u.ID = uuidgen()
	now := nowMs()
	u.CreatedTime = now
	u.UpdatedTime = now

	_, err = db.Exec(`INSERT INTO users (id, email, password, full_name, is_admin, updated_time, created_time, email_confirmed, must_set_password, account_type, can_upload, max_item_size, can_share_folder, can_share_note, max_total_item_size, total_item_size, enabled, disabled_time, can_receive_folder, totp_secret, is_external, sso_auth_code, sso_auth_code_expire_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Email, u.Password, u.FullName, u.IsAdmin, u.UpdatedTime, u.CreatedTime, u.EmailConfirmed,
		u.MustSetPassword, u.AccountType, u.CanUpload, nullableInt64(u.MaxItemSize), nullableInt(u.CanShareFolder),
		nullableInt(u.CanShareNote), nullableInt64(u.MaxTotalItemSize), u.TotalItemSize, 1, 0,
		nullableInt(u.CanReceiveFolder), u.TotpSecret, u.IsExternal, u.SsoAuthCode, u.SsoAuthCodeExpireAt)
	if err != nil {
		if store.IsUniqueErr(err) {
			return nil, apperr.Unprocessable(fmt.Sprintf("there is already a user with this email: %s", u.Email))
		}
		return nil, err
	}
	return s.LoadUserByID(db, u.ID)
}

func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func (s *Service) UpdateUserFields(db store.Querier, id string, sets map[string]any) error {
	if len(sets) == 0 {
		return nil
	}
	var cols []string
	var args []any
	for k, v := range sets {
		cols = append(cols, k+" = ?")
		args = append(args, v)
	}
	args = append(args, id)
	_, err := db.Exec("UPDATE users SET "+strings.Join(cols, ", ")+" WHERE id = ?", args...)
	return err
}

func (s *Service) DeleteUser(db store.Querier, id string) error {
	if _, err := db.Exec("DELETE FROM sessions WHERE user_id = ?", id); err != nil {
		return err
	}
	if _, err := db.Exec("DELETE FROM applications WHERE user_id = ?", id); err != nil {
		return err
	}
	_, err := db.Exec("DELETE FROM users WHERE id = ?", id)
	return err
}

func (s *Service) PublicPrivateKey(db store.Querier, userID string) (map[string]any, error) {
	item, err := s.LoadItemByName(db, userID, "info.json")
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, apperr.BadRequest("The account of this user is not correctly initialised (missing info.json)")
	}
	withContent, err := s.LoadItemWithContentByID(db, item.ID)
	if err != nil {
		return nil, err
	}
	if withContent == nil {
		return nil, nil
	}
	syncInfo := map[string]any{}
	if err := json.Unmarshal(withContent.Content, &syncInfo); err != nil {
		return nil, err
	}
	ppk, _ := syncInfo["ppk"].(map[string]any)
	if ppk == nil {
		return nil, nil
	}
	value, _ := ppk["value"].(map[string]any)
	return value, nil
}

func (s *Service) AdminListUsers(db store.Querier) ([]map[string]any, error) {
	rows, err := db.Query("SELECT id, email, full_name, is_admin, account_type, created_time, updated_time FROM users ORDER BY email ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id string
		var email, fullName sql.NullString
		var isAdmin, accountType int
		var createdTime, updatedTime int64
		if err := rows.Scan(&id, &email, &fullName, &isAdmin, &accountType, &createdTime, &updatedTime); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id":           id,
			"email":        email.String,
			"full_name":    fullName.String,
			"is_admin":     isAdmin == 1,
			"account_type": accountType,
			"created_time": createdTime,
			"updated_time": updatedTime,
		})
	}
	return out, rows.Err()
}
