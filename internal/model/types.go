package model

import (
	"database/sql"
	"regexp"
	"strings"
)

type User struct {
	ID                  string
	Email               string
	Password            string
	FullName            string
	IsAdmin             int
	UpdatedTime         int64
	CreatedTime         int64
	EmailConfirmed      int
	MustSetPassword     int
	AccountType         int
	CanUpload           int
	MaxItemSize         *int64
	CanShareFolder      *int
	CanShareNote        *int
	MaxTotalItemSize    *int64
	TotalItemSize       int64
	Enabled             *int
	DisabledTime        int64
	CanReceiveFolder    *int
	TotpSecret          string
	IsExternal          int
	SsoAuthCode         string
	SsoAuthCodeExpireAt int64
}

const userColumns = "id, email, password, full_name, is_admin, updated_time, created_time, email_confirmed, must_set_password, account_type, can_upload, max_item_size, can_share_folder, can_share_note, max_total_item_size, total_item_size, enabled, disabled_time, can_receive_folder, totp_secret, is_external, sso_auth_code, sso_auth_code_expire_at"

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	u := &User{}
	var maxItem, maxTotal sql.NullInt64
	var canShare, canShareNote, enabled, canReceive sql.NullInt64
	err := sc.Scan(
		&u.ID, &u.Email, &u.Password, &u.FullName, &u.IsAdmin, &u.UpdatedTime, &u.CreatedTime,
		&u.EmailConfirmed, &u.MustSetPassword, &u.AccountType, &u.CanUpload,
		&maxItem, &canShare, &canShareNote, &maxTotal, &u.TotalItemSize,
		&enabled, &u.DisabledTime, &canReceive, &u.TotpSecret, &u.IsExternal,
		&u.SsoAuthCode, &u.SsoAuthCodeExpireAt,
	)
	if err != nil {
		return nil, err
	}
	if maxItem.Valid {
		v := maxItem.Int64
		u.MaxItemSize = &v
	}
	if maxTotal.Valid {
		v := maxTotal.Int64
		u.MaxTotalItemSize = &v
	}
	if canShare.Valid {
		v := int(canShare.Int64)
		u.CanShareFolder = &v
	}
	if canShareNote.Valid {
		v := int(canShareNote.Int64)
		u.CanShareNote = &v
	}
	if enabled.Valid {
		v := int(enabled.Int64)
		u.Enabled = &v
	}
	if canReceive.Valid {
		v := int(canReceive.Int64)
		u.CanReceiveFolder = &v
	}
	return u, nil
}

func (u *User) IsEnabled() bool {
	return u.Enabled == nil || *u.Enabled != 0
}

type accountPerms struct {
	canShareFolder   int
	canReceiveFolder int
	maxItemSize      int64
	maxTotalItemSize int64
}

var accountMetadata = map[int]accountPerms{
	0: {1, 1, 0, 0},
	1: {0, 1, 10 << 20, 2 << 30},
	2: {1, 1, 200 << 20, 30 << 30},
	3: {1, 1, 200 << 20, 50 << 30},
	4: {1, 1, 200 << 20, 100 << 30},
	5: {0, 0, 200 << 20, 1 << 20},
}

func getCanShareFolder(u *User) int {
	if u.CanShareFolder != nil {
		return *u.CanShareFolder
	}
	return accountMetadata[u.AccountType].canShareFolder
}

func getCanReceiveFolder(u *User) int {
	if u.CanReceiveFolder != nil {
		return *u.CanReceiveFolder
	}
	return accountMetadata[u.AccountType].canReceiveFolder
}

func getMaxItemSize(u *User) int64 {
	if u.MaxItemSize != nil {
		return *u.MaxItemSize
	}
	return accountMetadata[u.AccountType].maxItemSize
}

func getMaxTotalItemSize(u *User) int64 {
	if u.MaxTotalItemSize != nil {
		return *u.MaxTotalItemSize
	}
	return accountMetadata[u.AccountType].maxTotalItemSize
}

type Session struct {
	ID            string
	UserID        string
	AuthCode      string
	UpdatedTime   int64
	CreatedTime   int64
	ApplicationID *string
}

type Application struct {
	ID             string
	UserID         string
	Password       string
	Version        string
	Platform       int
	IP             string
	Type           int
	UpdatedTime    int64
	CreatedTime    int64
	LastAccessTime int64
}

type Item struct {
	ID                   string
	Name                 string
	MimeType             string
	UpdatedTime          int64
	CreatedTime          int64
	Content              []byte
	ContentSize          int64
	JopID                string
	JopParentID          string
	JopShareID           string
	JopType              int
	JopEncryptionApplied int
	JopUpdatedTime       int64
	OwnerID              string
	ContentStorageID     int
}

const itemBaseColumns = "id, name, mime_type, updated_time, created_time, content_size, jop_id, jop_parent_id, jop_share_id, jop_type, jop_encryption_applied, jop_updated_time, owner_id, content_storage_id"

func scanItemNoContent(sc interface{ Scan(...any) error }) (*Item, error) {
	it := &Item{}
	err := sc.Scan(&it.ID, &it.Name, &it.MimeType, &it.UpdatedTime, &it.CreatedTime, &it.ContentSize,
		&it.JopID, &it.JopParentID, &it.JopShareID, &it.JopType, &it.JopEncryptionApplied,
		&it.JopUpdatedTime, &it.OwnerID, &it.ContentStorageID)
	if err != nil {
		return nil, err
	}
	return it, nil
}

func scanItemWithContent(sc interface{ Scan(...any) error }) (*Item, error) {
	it := &Item{}
	err := sc.Scan(&it.ID, &it.Name, &it.MimeType, &it.UpdatedTime, &it.CreatedTime, &it.ContentSize,
		&it.JopID, &it.JopParentID, &it.JopShareID, &it.JopType, &it.JopEncryptionApplied,
		&it.JopUpdatedTime, &it.OwnerID, &it.ContentStorageID, &it.Content)
	if err != nil {
		return nil, err
	}
	return it, nil
}

const itemColumnsWithContent = itemBaseColumns + ", content"

type Share struct {
	ID          string
	OwnerID     string
	ItemID      string
	Type        int
	UpdatedTime int64
	CreatedTime int64
	FolderID    string
	NoteID      string
	MasterKeyID string
	Recursive   int
}

const shareColumns = "id, owner_id, item_id, type, updated_time, created_time, folder_id, note_id, master_key_id, `recursive`"

func scanShare(sc interface{ Scan(...any) error }) (*Share, error) {
	sh := &Share{}
	var rec sql.NullInt64
	err := sc.Scan(&sh.ID, &sh.OwnerID, &sh.ItemID, &sh.Type, &sh.UpdatedTime, &sh.CreatedTime,
		&sh.FolderID, &sh.NoteID, &sh.MasterKeyID, &rec)
	if err != nil {
		return nil, err
	}
	if rec.Valid {
		sh.Recursive = int(rec.Int64)
	}
	return sh, nil
}

func (sh *Share) ToApiOutput(requesterID string) map[string]any {
	out := map[string]any{}
	if sh.ID != "" {
		out["id"] = sh.ID
	}
	if sh.Type != 0 {
		out["type"] = sh.Type
	}
	if sh.FolderID != "" {
		out["folder_id"] = sh.FolderID
	}
	if sh.OwnerID != "" {
		out["owner_id"] = sh.OwnerID
	}
	if sh.NoteID != "" {
		out["note_id"] = sh.NoteID
	}
	if sh.MasterKeyID != "" {
		out["master_key_id"] = sh.MasterKeyID
	}
	return out
}

func (sh *Share) ToRawMap() map[string]any {
	return map[string]any{
		"id":            sh.ID,
		"owner_id":      sh.OwnerID,
		"item_id":       sh.ItemID,
		"type":          sh.Type,
		"updated_time":  sh.UpdatedTime,
		"created_time":  sh.CreatedTime,
		"folder_id":     sh.FolderID,
		"note_id":       sh.NoteID,
		"master_key_id": sh.MasterKeyID,
		"recursive":     sh.Recursive,
	}
}

type ShareUser struct {
	ID          string
	ShareID     string
	UserID      string
	Status      int
	UpdatedTime int64
	CreatedTime int64
	MasterKey   string
}

const shareUserColumns = "id, share_id, user_id, status, updated_time, created_time, master_key"

func scanShareUser(sc interface{ Scan(...any) error }) (*ShareUser, error) {
	su := &ShareUser{}
	if err := sc.Scan(&su.ID, &su.ShareID, &su.UserID, &su.Status, &su.UpdatedTime, &su.CreatedTime, &su.MasterKey); err != nil {
		return nil, err
	}
	return su, nil
}

func (su *ShareUser) ToRawMap() map[string]any {
	return map[string]any{
		"id":           su.ID,
		"share_id":     su.ShareID,
		"user_id":      su.UserID,
		"status":       su.Status,
		"updated_time": su.UpdatedTime,
		"created_time": su.CreatedTime,
		"master_key":   su.MasterKey,
	}
}

type Lock struct {
	ID          string `json:"id"`
	Type        int    `json:"type"`
	ClientType  int    `json:"clientType"`
	ClientID    string `json:"clientId"`
	UpdatedTime int64  `json:"updatedTime"`
}

type Change struct {
	Counter         int64
	ID              string
	ItemID          string
	ItemName        string
	PreviousShareID string
	ItemType        int
	Type            int
	UpdatedTime     int64
	CreatedTime     int64
	UserID          string
}

func mimeFromFilename(name string) string {
	lower := strings.ToLower(name)
	idx := strings.LastIndex(lower, ".")
	if idx < 0 {
		return ""
	}
	ext := lower[idx+1:]
	switch ext {
	case "md":
		return "text/markdown"
	case "json":
		return "application/json"
	case "txt":
		return "text/plain"
	case "html", "htm":
		return "text/html"
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "svg":
		return "image/svg+xml"
	case "pdf":
		return "application/pdf"
	case "mp3":
		return "audio/mpeg"
	case "mp4":
		return "video/mp4"
	case "css":
		return "text/css"
	case "js":
		return "application/javascript"
	}
	return ""
}

var extractNameRegex = regexp.MustCompile(`^root:/(.*):$`)
var joplinItemNameRegex = regexp.MustCompile(`^[0-9a-zA-Z]{32}\.md$`)

func isJoplinItemName(name string) bool { return joplinItemNameRegex.MatchString(name) }

func isJoplinResourceBlobPath(path string) bool { return strings.HasPrefix(path, ".resource/") }

func resourceBlobPath(resourceID string) string { return ".resource/" + resourceID }

func canBeSharedName(name string) bool {
	return isJoplinItemName(name) || isJoplinResourceBlobPath(name)
}

func pathToName(path string) string {
	if path == "root" {
		return ""
	}
	if m := extractNameRegex.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	return path
}

func shouldRecordChange(itemName string) bool {
	return isJoplinItemName(itemName) || isJoplinResourceBlobPath(itemName)
}

func (it *Item) IsRootSharedFolder() bool {
	return it.JopType == ModelTypeFolder && it.JopParentID == "" && it.JopShareID != ""
}

func (it *Item) isEncrypted() bool {
	return it.JopEncryptionApplied != 0
}
