package model

import (
	"database/sql"
	"fmt"
	"joplin-go/internal/apperr"
	"joplin-go/internal/store"
	"strings"
)

func LoadShare(db store.Querier, id string) (*Share, error) {
	sh, err := scanShare(db.QueryRow("SELECT "+shareColumns+" FROM shares WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return sh, nil
}

func ShareByItemID(db store.Querier, itemID string) (*Share, error) {
	sh, err := scanShare(db.QueryRow("SELECT "+shareColumns+" FROM shares WHERE item_id = ? LIMIT 1", itemID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return sh, nil
}

func SharesByItemIDs(db store.Querier, itemIDs []string) ([]*Share, error) {
	if len(itemIDs) == 0 {
		return nil, nil
	}
	rows, err := db.Query("SELECT "+shareColumns+" FROM shares WHERE item_id IN ("+store.Placeholders(len(itemIDs))+")", store.StringArgs(itemIDs)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Share
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func ItemShare(db store.Querier, shareType int, itemID string) (*Share, error) {
	sh, err := scanShare(db.QueryRow("SELECT "+shareColumns+" FROM shares WHERE item_id = ? AND type = ? LIMIT 1", itemID, shareType))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return sh, nil
}

func ItemIsShared(db store.Querier, shareType int, itemID string) (bool, error) {
	sh, err := ItemShare(db, shareType, itemID)
	if err != nil {
		return false, err
	}
	return sh != nil, nil
}

func shareByUserAndItemID(db store.Querier, userID, itemID string, shareType *int) (*Share, error) {
	query := "SELECT " + shareColumns + " FROM shares WHERE owner_id = ? AND item_id = ?"
	args := []any{userID, itemID}
	if shareType != nil {
		query += " AND type = ?"
		args = append(args, *shareType)
	}
	query += " LIMIT 1"
	sh, err := scanShare(db.QueryRow(query, args...))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return sh, nil
}

func shareByUserItemAndRecursive(db store.Querier, userID, itemID string, recursive int) (*Share, error) {
	sh, err := scanShare(db.QueryRow("SELECT "+shareColumns+" FROM shares WHERE owner_id = ? AND item_id = ? AND `recursive` = ? LIMIT 1", userID, itemID, recursive))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return sh, nil
}

func shareByItemAndRecursiveWithEnabledOwner(db store.Querier, itemID string, recursive int) (*Share, error) {
	cols := qualifyColumns(shareColumns, "shares")
	sh, err := scanShare(db.QueryRow("SELECT "+cols+" FROM shares INNER JOIN users ON users.id = shares.owner_id INNER JOIN user_items ON user_items.user_id = shares.owner_id WHERE shares.item_id = ? AND shares.`recursive` = ? AND users.enabled = 1 AND user_items.item_id = ? LIMIT 1", itemID, recursive, itemID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return sh, nil
}

func SharesByUser(db store.Querier, ownerID string, shareType *int) ([]*Share, error) {
	query := "SELECT " + shareColumns + " FROM shares WHERE owner_id = ?"
	args := []any{ownerID}
	if shareType != nil {
		query += " AND type = ?"
		args = append(args, *shareType)
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Share
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func ParticipatedSharesByUser(db store.Querier, userID string, shareType *int) ([]*Share, error) {
	query := "SELECT " + shareColumns + " FROM shares WHERE id IN (SELECT share_id FROM share_users WHERE user_id = ? AND status = ?)"
	args := []any{userID, ShareUserStatusAccepted}
	if shareType != nil {
		query += " AND type = ?"
		args = append(args, *shareType)
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Share
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func AllShareUserIDs(db store.Querier, share *Share) ([]string, error) {
	rows, err := db.Query("SELECT user_id FROM share_users WHERE share_id = ? AND status = ?", share.ID, ShareUserStatusAccepted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{share.OwnerID}
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		ids = append(ids, uid)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return uniqueStrings(ids), nil
}

func LoadShareUser(db store.Querier, id string) (*ShareUser, error) {
	su, err := scanShareUser(db.QueryRow("SELECT "+shareUserColumns+" FROM share_users WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return su, nil
}

func ShareUserByShareAndUserID(db store.Querier, shareID, userID string) (*ShareUser, error) {
	su, err := scanShareUser(db.QueryRow("SELECT "+shareUserColumns+" FROM share_users WHERE share_id = ? AND user_id = ? LIMIT 1", shareID, userID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return su, nil
}

func ShareUsersByShareID(db store.Querier, shareID string, status *int) ([]*ShareUser, error) {
	query := "SELECT " + shareUserColumns + " FROM share_users WHERE share_id = ?"
	args := []any{shareID}
	if status != nil {
		query += " AND status = ?"
		args = append(args, *status)
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ShareUser
	for rows.Next() {
		su, err := scanShareUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, su)
	}
	return out, rows.Err()
}

func ShareUsersByUserID(db store.Querier, userID string) ([]*ShareUser, error) {
	rows, err := db.Query("SELECT "+shareUserColumns+" FROM share_users WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ShareUser
	for rows.Next() {
		su, err := scanShareUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, su)
	}
	return out, rows.Err()
}

func (s *Service) checkShareCreateAllowed(db store.Querier, user *User, share *Share) error {
	if share.Type == ShareTypeFolder && getCanShareFolder(user) == 0 {
		return apperr.Forbidden("The sharing feature is not enabled for this account")
	}
	has, err := s.UserHasItem(db, user.ID, share.ItemID)
	if err != nil {
		return err
	}
	if !has {
		return apperr.Forbidden("cannot share an item not owned by the user")
	}
	if share.Type == ShareTypeFolder {
		item, err := s.LoadItemByJopID(db, user.ID, share.FolderID)
		if err != nil {
			return err
		}
		if item != nil && item.JopParentID != "" {
			return apperr.Forbidden("A shared notebook must be at the root")
		}
	}
	return nil
}

func (s *Service) validateShare(db store.Querier, share *Share) error {
	if share.Type != ShareTypeNote && share.Type != ShareTypePublishedFolder && share.Type != ShareTypeFolder {
		return apperr.BadRequest(fmt.Sprintf("Invalid share type: %d", share.Type))
	}
	if share.Type != ShareTypeNote {
		shared, err := ItemIsShared(db, share.Type, share.ItemID)
		if err != nil {
			return err
		}
		if shared {
			return apperr.BadRequest("A shared item cannot be shared again")
		}
	}
	item, err := LoadItemByID(db, share.ItemID)
	if err != nil {
		return err
	}
	if item == nil {
		return apperr.NotFound(fmt.Sprintf("Could not find item: %s", share.ItemID))
	}
	return nil
}

func insertShare(db store.Querier, share *Share) error {
	_, err := db.Exec("INSERT INTO shares (id, owner_id, item_id, type, updated_time, created_time, folder_id, note_id, master_key_id, `recursive`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		share.ID, share.OwnerID, share.ItemID, share.Type, share.UpdatedTime, share.CreatedTime, share.FolderID, share.NoteID, share.MasterKeyID, share.Recursive)
	return err
}

func (s *Service) ShareFolder(db store.Querier, owner *User, folderID, masterKeyID string) (*Share, error) {
	folderItem, err := s.LoadItemByJopID(db, owner.ID, folderID)
	if err != nil {
		return nil, err
	}
	if folderItem == nil {
		return nil, apperr.NotFound(fmt.Sprintf("No such folder: %s", folderID))
	}
	t := ShareTypeFolder
	existing, err := shareByUserAndItemID(db, owner.ID, folderItem.ID, &t)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}
	now := nowMs()
	share := &Share{
		ID: uuidgen(), OwnerID: owner.ID, ItemID: folderItem.ID, Type: ShareTypeFolder,
		UpdatedTime: now, CreatedTime: now, FolderID: folderID, MasterKeyID: masterKeyID,
	}
	if err := s.checkShareCreateAllowed(db, owner, share); err != nil {
		return nil, err
	}
	if err := s.validateShare(db, share); err != nil {
		return nil, err
	}
	if err := insertShare(db, share); err != nil {
		return nil, err
	}
	return share, nil
}

func (s *Service) SharePublishedFolder(db store.Querier, owner *User, folderID string) (*Share, error) {
	folderItem, err := s.LoadItemByJopID(db, owner.ID, folderID)
	if err != nil {
		return nil, err
	}
	if folderItem == nil {
		return nil, apperr.NotFound(fmt.Sprintf("No such folder: %s", folderID))
	}
	t := ShareTypePublishedFolder
	existing, err := shareByUserAndItemID(db, owner.ID, folderItem.ID, &t)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}
	now := nowMs()
	share := &Share{
		ID: uuidgen(), OwnerID: owner.ID, ItemID: folderItem.ID, Type: ShareTypePublishedFolder,
		UpdatedTime: now, CreatedTime: now, FolderID: folderID,
	}
	if err := s.checkShareCreateAllowed(db, owner, share); err != nil {
		return nil, err
	}
	if err := s.validateShare(db, share); err != nil {
		return nil, err
	}
	if err := insertShare(db, share); err != nil {
		return nil, err
	}
	return share, nil
}

func (s *Service) ShareNote(db store.Querier, owner *User, noteID, masterKeyID string, recursive bool) (*Share, error) {
	noteItem, err := s.LoadItemByJopID(db, owner.ID, noteID)
	if err != nil {
		return nil, err
	}
	if noteItem == nil {
		return nil, apperr.NotFound(fmt.Sprintf("No such note: %s", noteID))
	}
	rec := 0
	if recursive {
		rec = 1
	}
	existing, err := shareByUserItemAndRecursive(db, owner.ID, noteItem.ID, rec)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}
	existing, err = shareByItemAndRecursiveWithEnabledOwner(db, noteItem.ID, rec)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}
	now := nowMs()
	share := &Share{
		ID: uuidgen(), OwnerID: owner.ID, ItemID: noteItem.ID, Type: ShareTypeNote,
		UpdatedTime: now, CreatedTime: now, NoteID: noteID, MasterKeyID: masterKeyID, Recursive: rec,
	}
	if err := s.checkShareCreateAllowed(db, owner, share); err != nil {
		return nil, err
	}
	if err := s.validateShare(db, share); err != nil {
		return nil, err
	}
	if err := insertShare(db, share); err != nil {
		return nil, err
	}
	return share, nil
}

func deleteUserItemsByShareAndUser(db store.Querier, shareID, userID string, recordChanges bool) error {
	rows, err := db.Query("SELECT user_items.item_id FROM user_items INNER JOIN items ON items.id = user_items.item_id WHERE items.jop_share_id = ? AND user_items.user_id = ?", shareID, userID)
	if err != nil {
		return err
	}
	var itemIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		itemIDs = append(itemIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, itemID := range itemIDs {
		if err := removeUserItem(db, userID, itemID, shareID, recordChanges); err != nil {
			if apperr.HTTPCode(err) == 404 {
				continue
			}
			return err
		}
	}
	return nil
}

func DeleteShareUser(db store.Querier, su *ShareUser) error {
	if err := deleteUserItemsByShareAndUser(db, su.ShareID, su.UserID, true); err != nil {
		return err
	}
	_, err := db.Exec("DELETE FROM share_users WHERE id = ?", su.ID)
	return err
}

func DeleteShare(db store.Querier, share *Share) error {
	if share.Type == ShareTypeFolder {
		sus, err := ShareUsersByShareID(db, share.ID, nil)
		if err != nil {
			return err
		}
		for _, su := range sus {
			if err := DeleteShareUser(db, su); err != nil {
				return err
			}
		}
	}
	_, err := db.Exec("DELETE FROM shares WHERE id = ?", share.ID)
	return err
}

func (s *Service) CreateSharedFolderUserItems(db store.Querier, shareID, userID string) ([]string, error) {
	rows, err := db.Query("SELECT "+itemBaseColumns+" FROM items WHERE jop_share_id = ?", shareID)
	if err != nil {
		return nil, err
	}
	var items []*Item
	for rows.Next() {
		it, err := scanItemNoContent(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var skipped []string
	for _, it := range items {
		nameTaken, err := addUserItem(db, userID, it, true)
		if err != nil {
			return nil, err
		}
		if nameTaken {
			skipped = append(skipped, it.ID)
		}
	}
	return skipped, nil
}

func (s *Service) AddShareUserByEmail(db store.Querier, shareID, email, masterKey string) (*ShareUser, error) {
	share, err := LoadShare(db, shareID)
	if err != nil {
		return nil, err
	}
	if share == nil {
		return nil, apperr.NotFound(fmt.Sprintf("No such share: %s", shareID))
	}
	user, err := s.LoadUserByEmail(db, email)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, apperr.NotFound(fmt.Sprintf("No such user: %s", email))
	}
	now := nowMs()
	su := &ShareUser{
		ID: uuidgen(), ShareID: shareID, UserID: user.ID, Status: ShareUserStatusWaiting,
		UpdatedTime: now, CreatedTime: now, MasterKey: masterKey,
	}
	_, err = db.Exec("INSERT INTO share_users (id, share_id, user_id, status, updated_time, created_time, master_key) VALUES (?, ?, ?, ?, ?, ?, ?)",
		su.ID, su.ShareID, su.UserID, su.Status, su.UpdatedTime, su.CreatedTime, su.MasterKey)
	if err != nil {
		return nil, err
	}
	return su, nil
}

func (s *Service) SetShareUserStatus(db store.Querier, shareID, userID string, status int) (*ShareUser, error) {
	su, err := ShareUserByShareAndUserID(db, shareID, userID)
	if err != nil {
		return nil, err
	}
	if su == nil {
		return nil, apperr.NotFound(fmt.Sprintf("Item has not been shared with this user: %s / %s", shareID, userID))
	}
	if su.Status == status {
		return nil, apperr.BadRequest(fmt.Sprintf("Share %s status is already %d", shareID, status))
	}
	share, err := LoadShare(db, shareID)
	if err != nil {
		return nil, err
	}
	if share == nil {
		return nil, apperr.NotFound(fmt.Sprintf("No such share: %s", shareID))
	}
	if status == ShareUserStatusAccepted {
		owner, err := s.LoadUserByID(db, share.OwnerID)
		if err != nil {
			return nil, err
		}
		if owner == nil || !owner.IsEnabled() {
			return nil, apperr.Forbidden("This invitation can no longer be accepted, because the account that sent it is disabled.")
		}
		shareItemRows, err := db.Query("SELECT id, name FROM items WHERE jop_share_id = ?", shareID)
		if err != nil {
			return nil, err
		}
		type shareItem struct{ id, name string }
		var shareItems []shareItem
		for shareItemRows.Next() {
			var si shareItem
			if err := shareItemRows.Scan(&si.id, &si.name); err != nil {
				shareItemRows.Close()
				return nil, err
			}
			shareItems = append(shareItems, si)
		}
		shareItemRows.Close()
		if err := shareItemRows.Err(); err != nil {
			return nil, err
		}
		for _, si := range shareItems {
			var existingID string
			err := db.QueryRow("SELECT items.id FROM items INNER JOIN user_items ON user_items.item_id = items.id WHERE user_items.user_id = ? AND items.name = ? LIMIT 1", userID, si.name).Scan(&existingID)
			if err == nil && existingID != si.id {
				return nil, apperr.Conflict("This notebook cannot be accepted because your account already contains a copy of it, or of some of its notes. This can happen if it was previously synchronised with your account. To accept it, first permanently delete that copy (delete it, then empty the trash) and synchronise.")
			}
			if err != nil && err != sql.ErrNoRows {
				return nil, err
			}
		}
		if _, err := s.CreateSharedFolderUserItems(db, shareID, userID); err != nil {
			return nil, err
		}
	}

	now := nowMs()
	su.Status = status
	su.UpdatedTime = now
	_, err = db.Exec("UPDATE share_users SET status = ?, updated_time = ? WHERE id = ?", status, now, su.ID)
	if err != nil {
		return nil, err
	}
	return su, nil
}

func (s *Service) userItemIDsByName(db store.Querier, userID string, names []string) (map[string]string, error) {
	out := map[string]string{}
	for i := 0; i < len(names); i += 500 {
		end := i + 500
		if end > len(names) {
			end = len(names)
		}
		chunk := names[i:end]
		rows, err := db.Query("SELECT items.id, items.name FROM items INNER JOIN user_items ON user_items.item_id = items.id WHERE user_items.user_id = ? AND items.name IN ("+store.Placeholders(len(chunk))+")", append([]any{userID}, store.StringArgs(chunk)...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return nil, err
			}
			out[name] = id
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) ShareUsersCheckAllowed(db store.Querier, user *User, action string, su *ShareUser) error {
	switch action {
	case "create":
		share, err := LoadShare(db, su.ShareID)
		if err != nil {
			return err
		}
		if share == nil || share.OwnerID != user.ID {
			return apperr.Forbidden("no access to the share object")
		}
		recipient, err := s.LoadUserByID(db, su.UserID)
		if err != nil {
			return err
		}
		if recipient == nil || !recipient.IsEnabled() {
			return apperr.Forbidden("the recipient account is disabled")
		}
		if getCanReceiveFolder(recipient) == 0 {
			return apperr.Forbidden("The sharing feature is not enabled for the recipient account")
		}
		if share.OwnerID == su.UserID {
			return apperr.Forbidden("cannot share an item with yourself")
		}
		existing, err := ShareUserByShareAndUserID(db, share.ID, su.UserID)
		if err != nil {
			return err
		}
		if existing != nil {
			return apperr.Forbidden("already shared with this user")
		}
	case "update":
		if user.ID != su.UserID {
			share, err := LoadShare(db, su.ShareID)
			if err != nil {
				return err
			}
			if share == nil {
				return apperr.BadRequest(fmt.Sprintf("No such share: %s", su.ShareID))
			}
			if share.OwnerID != user.ID {
				return apperr.Forbidden("cannot change someone else's share")
			}
		}
	case "delete":
		share, err := LoadShare(db, su.ShareID)
		if err != nil {
			return err
		}
		if share == nil || share.OwnerID != user.ID {
			return apperr.Forbidden("only the owner of a share can add or remove recipients")
		}
	}
	return nil
}

func shareURL(shareOwnerID, shareID string) string {
	return fmt.Sprintf("%s/shares/%s", strings.TrimRight("", "/"), shareID)
}
