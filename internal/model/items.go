package model

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"joplin-go/internal/apperr"
	"joplin-go/internal/joplin"
	"joplin-go/internal/storage"
	"joplin-go/internal/store"
)

type SaveFromRawItem struct {
	Name string
	Body []byte
}

type SaveResult struct {
	Item *Item
	Err  error
}

func itemApiOutput(it *Item) map[string]any {
	return map[string]any{
		"id":           it.ID,
		"name":         it.Name,
		"updated_time": it.UpdatedTime,
		"created_time": it.CreatedTime,
	}
}

func LoadItemByID(db store.Querier, id string) (*Item, error) {
	it, err := scanItemNoContent(db.QueryRow("SELECT "+itemBaseColumns+" FROM items WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return it, nil
}

func (s *Service) LoadItemWithContentByID(db store.Querier, id string) (*Item, error) {
	it, err := scanItemWithContent(db.QueryRow("SELECT "+itemColumnsWithContent+" FROM items WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.hydrateItems([]*Item{it}); err != nil {
		return nil, err
	}
	return it, nil
}

func (s *Service) hydrateItems(items []*Item) error {
	if s.Storage == nil {
		return nil
	}
	for _, it := range items {
		if it == nil || len(it.Content) > 0 || it.ContentStorageID == storage.DatabaseStorageID || it.ContentSize == 0 {
			continue
		}
		b, err := s.Storage.Read(it.ID)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				it.Content = []byte{}
				continue
			}
			return err
		}
		it.Content = b
	}
	return nil
}

func (s *Service) storeContent(item *Item) error {
	if s.Storage == nil {
		item.ContentStorageID = storage.DatabaseStorageID
		return nil
	}
	if err := s.Storage.Write(item.ID, item.Content); err != nil {
		return err
	}
	item.ContentStorageID = s.Storage.ID()
	item.Content = []byte{}
	return nil
}

func (s *Service) LoadItemsByNames(db store.Querier, userIDs []string, names []string, withContent bool) ([]*Item, error) {
	if len(names) == 0 || len(userIDs) == 0 {
		return nil, nil
	}
	cols := itemBaseColumns
	if withContent {
		cols = itemColumnsWithContent
	}
	cols = qualifyColumns(cols, "items")

	var shareableNames, ownedNames []string
	for _, n := range names {
		if canBeSharedName(n) {
			shareableNames = append(shareableNames, n)
		} else {
			ownedNames = append(ownedNames, n)
		}
	}

	uidPlaceholders := store.Placeholders(len(userIDs))
	uidArgs := store.StringArgs(userIDs)

	var out []*Item
	run := func(queryNames []string, ownerOnly bool) error {
		args := append([]any{}, uidArgs...)
		args = append(args, store.StringArgs(queryNames)...)
		query := "SELECT DISTINCT " + cols + " FROM user_items LEFT JOIN items ON items.id = user_items.item_id WHERE user_items.user_id IN (" + uidPlaceholders + ") AND items.name IN (" + store.Placeholders(len(queryNames)) + ")"
		if ownerOnly {
			query += " AND items.owner_id IN (" + uidPlaceholders + ")"
			args = append(args, uidArgs...)
		}
		rows, err := db.Query(query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it *Item
			var err error
			if withContent {
				it, err = scanItemWithContent(rows)
			} else {
				it, err = scanItemNoContent(rows)
			}
			if err != nil {
				return err
			}
			out = append(out, it)
		}
		return rows.Err()
	}

	if len(shareableNames) > 0 {
		if err := run(shareableNames, false); err != nil {
			return nil, err
		}
	}
	if len(ownedNames) > 0 {
		if err := run(ownedNames, true); err != nil {
			return nil, err
		}
	}
	if withContent {
		if err := s.hydrateItems(out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func qualifyColumns(cols, table string) string {
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if strings.Contains(p, ".") {
			continue
		}
		parts[i] = table + "." + p
	}
	return strings.Join(parts, ", ")
}

func (s *Service) MostRecentlyUpdated(db store.Querier, items []*Item) (*Item, error) {
	if len(items) == 0 {
		return nil, nil
	}
	if len(items) == 1 {
		return items[0], nil
	}
	var latestID string
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	args := store.StringArgs(ids)
	err := db.QueryRow("SELECT id FROM items WHERE id IN ("+store.Placeholders(len(ids))+") ORDER BY updated_time DESC, id ASC LIMIT 1", args...).Scan(&latestID)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.ID == latestID {
			return it, nil
		}
	}
	return items[0], nil
}

func (s *Service) LoadItemByName(db store.Querier, userID, name string) (*Item, error) {
	items, err := s.LoadItemsByNames(db, []string{userID}, []string{name}, false)
	if err != nil {
		return nil, err
	}
	return s.MostRecentlyUpdated(db, items)
}

func (s *Service) LoadItemsByJopIDs(db store.Querier, userIDs []string, jopIDs []string, withContent bool) ([]*Item, error) {
	if len(jopIDs) == 0 || len(userIDs) == 0 {
		return nil, nil
	}
	cols := itemBaseColumns
	if withContent {
		cols = itemColumnsWithContent
	}
	cols = qualifyColumns(cols, "items")
	query := "SELECT DISTINCT " + cols + " FROM user_items LEFT JOIN items ON items.id = user_items.item_id WHERE user_items.user_id IN (" + store.Placeholders(len(userIDs)) + ") AND items.jop_id IN (" + store.Placeholders(len(jopIDs)) + ")"
	args := append(store.StringArgs(userIDs), store.StringArgs(jopIDs)...)
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Item
	for rows.Next() {
		var it *Item
		if withContent {
			it, err = scanItemWithContent(rows)
		} else {
			it, err = scanItemNoContent(rows)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if withContent {
		if err := s.hydrateItems(out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) LoadItemByJopID(db store.Querier, userID, jopID string) (*Item, error) {
	items, err := s.LoadItemsByJopIDs(db, []string{userID}, []string{jopID}, false)
	if err != nil {
		return nil, err
	}
	return s.MostRecentlyUpdated(db, items)
}

func (s *Service) LoadItemsByJopParentID(db store.Querier, userIDs []string, parentID string) ([]*Item, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	cols := qualifyColumns(itemBaseColumns, "items")
	query := "SELECT DISTINCT " + cols + " FROM user_items LEFT JOIN items ON items.id = user_items.item_id WHERE user_items.user_id IN (" + store.Placeholders(len(userIDs)) + ") AND items.jop_parent_id = ?"
	args := append(store.StringArgs(userIDs), parentID)
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Item
	for rows.Next() {
		it, err := scanItemNoContent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Service) UserHasItem(db store.Querier, userID, itemID string) (bool, error) {
	var id int64
	err := db.QueryRow("SELECT id FROM user_items WHERE user_id = ? AND item_id = ? LIMIT 1", userID, itemID).Scan(&id)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) Children(db store.Querier, userID, pathQuery string, limit, page int, orderBy, orderDir string) (map[string]any, error) {
	if orderBy == "" {
		orderBy = "updated_time"
	}
	if orderDir != "asc" && orderDir != "desc" {
		return nil, apperr.BadRequest(fmt.Sprintf("Invalid order_dir parameter: %s", orderDir))
	}
	where := "user_items.user_id = ?"
	args := []any{userID}
	if pathQuery != "" {
		sqlLike := strings.Replace(pathQuery, "/*", "/%", 1)
		where += " AND items.name LIKE ?"
		args = append(args, sqlLike)
	}
	query := "SELECT items.id, items.name, items.updated_time FROM user_items INNER JOIN items ON user_items.item_id = items.id WHERE " + where + " ORDER BY items." + orderBy + " " + orderDir + " LIMIT ? OFFSET ?"
	args = append(args, limit, (page-1)*limit)
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, name string
		var updated int64
		if err := rows.Scan(&id, &name, &updated); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"id": id, "name": name, "updated_time": updated})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	hasMore := len(items) >= limit
	out := map[string]any{"items": items, "has_more": hasMore}
	if hasMore {
		out["cursor"] = encodeCursorPagination(limit, page, orderBy, orderDir)
	} else {
		out["cursor"] = nil
	}
	return out, nil
}

func (s *Service) CheckItemAllowed(db store.Querier, user *User, action string, item *Item) error {
	if item == nil {
		return nil
	}
	if action != "create" && action != "update" && action != "delete" {
		return nil
	}
	if item.JopShareID == "" {
		return nil
	}
	share, err := LoadShare(db, item.JopShareID)
	if err != nil {
		return err
	}
	if share == nil {
		return nil
	}
	if share.OwnerID != user.ID {
		su, err := ShareUserByShareAndUserID(db, share.ID, user.ID)
		if err != nil {
			return err
		}
		if su == nil || su.Status != ShareUserStatusAccepted {
			return apperr.Forbidden("user has no access to this share")
		}
	}
	return nil
}

func (s *Service) checkCanChangeShareRootFolder(db store.Querier, user *User, itemID, previousShareID string) error {
	if previousShareID == "" {
		return nil
	}
	share, err := LoadShare(db, previousShareID)
	if err != nil {
		return err
	}
	if share == nil || share.ItemID != itemID || share.OwnerID == user.ID {
		return nil
	}
	return apperr.NewCode(403, "Only the share owner can move or unshare its root folder", apperr.CodeIsReadOnly)
}

func (s *Service) checkMaxItemSizeLimit(user *User, buffer []byte, item *Item, joplinItem map[string]any) error {
	itemSize := int64(len(buffer))
	itemTitle := ""
	if joplinItem != nil {
		itemTitle = valueToString(joplinItem["title"])
	}
	isNote := joplinItem != nil && toInt(joplinItem["type_"]) == ModelTypeNote
	kind := "attachment"
	if isNote {
		kind = "note"
	}
	displayName := item.Name
	if itemTitle != "" {
		displayName = itemTitle
	}

	maxItemSize := getMaxItemSize(user)
	maxSize := float64(maxItemSize)
	if item.isEncrypted() {
		maxSize = maxSize * 2.2
	}
	if maxSize > 0 && float64(itemSize) > maxSize {
		return apperr.PayloadTooLarge(fmt.Sprintf("Cannot save %s \"%s\" because it is larger than the allowed limit (%s)", kind, displayName, formatBytes(maxItemSize)))
	}
	if itemSize > s.Cfg.ItemSizeHardLimit {
		return apperr.PayloadTooLarge(fmt.Sprintf("Uploading items larger than %s is currently disabled", formatBytes(s.Cfg.ItemSizeHardLimit)))
	}
	isWhiteListed := itemSize < 200 && strings.HasPrefix(item.Name, "locks/")
	if !isWhiteListed {
		maxTotal := float64(getMaxTotalItemSize(user)) * 1.5
		if maxTotal > 0 && float64(user.TotalItemSize+itemSize) >= maxTotal {
			return apperr.PayloadTooLarge(fmt.Sprintf("Cannot save %s \"%s\" because it would go over the total allowed size (%s) for this account", kind, displayName, formatBytes(int64(maxTotal))))
		}
	}
	return nil
}

func (s *Service) SaveFromRawContent(db store.Querier, user *User, rawItems []SaveFromRawItem, shareID string) (map[string]*SaveResult, error) {
	if user.CanUpload == 0 {
		return nil, apperr.Forbidden("Uploading content is disabled")
	}

	names := make([]string, 0, len(rawItems))
	for _, r := range rawItems {
		names = append(names, r.Name)
	}
	existingItems, err := s.LoadItemsByNames(db, []string{user.ID}, names, false)
	if err != nil {
		return nil, err
	}

	type processed struct {
		item            *Item
		err             error
		isNew           bool
		isNote          bool
		resourceIDs     []string
		joplinItem      map[string]any
		previousShareID string
	}

	results := map[string]*processed{}

	for _, raw := range rawItems {
		item := &Item{Name: raw.Name}
		isJoplin := isJoplinItemName(raw.Name)
		var joplinItem map[string]any
		var resourceIDs []string
		isNote := false

		if isJoplin {
			joplinItem, err = joplin.UnserializeJoplinItem(string(raw.Body))
			if err != nil {
				results[raw.Name] = &processed{err: err}
				continue
			}
			nullByteErr := false
			for k, v := range joplinItem {
				if s, ok := v.(string); ok && strings.Contains(s, "\x00") {
					results[raw.Name] = &processed{err: apperr.Unprocessable(fmt.Sprintf("Item %s cannot be saved because its %s contains a null byte", raw.Name, k))}
					nullByteErr = true
					break
				}
			}
			if nullByteErr {
				continue
			}
			jopID := valueToString(joplinItem["id"])
			if raw.Name != jopID+".md" {
				results[raw.Name] = &processed{err: apperr.Unprocessable(fmt.Sprintf("Item %s cannot be saved because its id does not match its name: %s", raw.Name, jopID))}
				continue
			}
			isNote = toInt(joplinItem["type_"]) == ModelTypeNote
			if isNote {
				resourceIDs = joplin.LinkedResourceIDs(valueToString(joplinItem["body"]))
			}
			item.JopID = jopID
			item.JopParentID = valueToString(joplinItem["parent_id"])
			item.JopType = toInt(joplinItem["type_"])
			item.JopEncryptionApplied = toInt(joplinItem["encryption_applied"])
			item.JopShareID = valueToString(joplinItem["share_id"])
			item.JopUpdatedTime = toInt64(joplinItem["updated_time"])

			toSave := map[string]any{}
			for k, v := range joplinItem {
				switch k {
				case "id", "parent_id", "share_id", "type_", "encryption_applied", "updated_time":
					continue
				}
				toSave[k] = v
			}
			content, err := json.Marshal(toSave)
			if err != nil {
				results[raw.Name] = &processed{err: err}
				continue
			}
			item.Content = content
		} else {
			item.Content = raw.Body
		}

		if shareID != "" {
			if !isJoplinResourceBlobPath(raw.Name) {
				results[raw.Name] = &processed{err: apperr.Unprocessable(fmt.Sprintf("Only resource blobs can be associated with a share via share_id: %s", raw.Name))}
				continue
			}
			item.JopShareID = shareID
		}

		var sameName, sameShare []*Item
		for _, ex := range existingItems {
			if ex.Name == raw.Name {
				sameName = append(sameName, ex)
				if ex.JopShareID == item.JopShareID {
					sameShare = append(sameShare, ex)
				}
			}
		}
		candidates := sameShare
		if len(candidates) == 0 {
			candidates = sameName
		}
		existingItem, err := s.MostRecentlyUpdated(db, candidates)
		if err != nil {
			results[raw.Name] = &processed{err: err}
			continue
		}

		previousShareID := ""
		if existingItem != nil {
			if err := s.CheckItemAllowed(db, user, "update", existingItem); err != nil {
				results[raw.Name] = &processed{err: err}
				continue
			}
			previousShareID = existingItem.JopShareID
			if isJoplin && existingItem.JopType != 0 && existingItem.JopType != item.JopType {
				results[raw.Name] = &processed{err: apperr.Unprocessable(fmt.Sprintf("Item %s cannot change its type", raw.Name))}
				continue
			}
			item.ID = existingItem.ID
		}

		itemToCheck := *item
		if !isJoplin {
			if itemToCheck.JopType == 0 {
				itemToCheck.JopType = ModelTypeResource
			}
		}
		if existingItem == nil {
			if err := s.CheckItemAllowed(db, user, "create", &itemToCheck); err != nil {
				results[raw.Name] = &processed{err: err}
				continue
			}
		} else {
			newShareID := item.JopShareID
			parentChanged := isJoplin && item.JopParentID != existingItem.JopParentID
			if previousShareID != newShareID {
				if err := s.CheckItemAllowed(db, user, "update", &itemToCheck); err != nil {
					results[raw.Name] = &processed{err: err}
					continue
				}
			}
			if existingItem.JopType == ModelTypeFolder && (previousShareID != newShareID || parentChanged) {
				if err := s.checkCanChangeShareRootFolder(db, user, existingItem.ID, previousShareID); err != nil {
					results[raw.Name] = &processed{err: err}
					continue
				}
			}
		}

		if err := s.checkMaxItemSizeLimit(user, raw.Body, item, joplinItem); err != nil {
			results[raw.Name] = &processed{err: err}
			continue
		}

		results[raw.Name] = &processed{
			item:            item,
			isNew:           existingItem == nil,
			isNote:          isNote,
			resourceIDs:     resourceIDs,
			joplinItem:      joplinItem,
			previousShareID: previousShareID,
		}
	}

	output := map[string]*SaveResult{}
	for _, raw := range rawItems {
		p, ok := results[raw.Name]
		if !ok {
			continue
		}
		if p.err != nil {
			output[raw.Name] = &SaveResult{Err: p.err}
			continue
		}

		sp := "sp_" + uuidgen()
		if _, err := db.Exec("SAVEPOINT " + sp); err != nil {
			return nil, err
		}
		saved, err := s.saveItemForUser(db, user.ID, p.item, p.isNew, p.previousShareID)
		if err == nil && p.isNote {
			if _, err = db.Exec("DELETE FROM item_resources WHERE item_id = ?", saved.ID); err == nil {
				for _, rid := range p.resourceIDs {
					if _, err = db.Exec("INSERT IGNORE INTO item_resources (item_id, resource_id) VALUES (?, ?)", saved.ID, rid); err != nil {
						break
					}
				}
			}
		}
		if err == nil {
			err = s.syncItemShareAccess(db, saved, p.previousShareID, user.ID)
		}
		if err != nil {
			_, _ = db.Exec("ROLLBACK TO SAVEPOINT " + sp)
			output[raw.Name] = &SaveResult{Err: err}
			continue
		}
		_, _ = db.Exec("RELEASE SAVEPOINT " + sp)
		output[raw.Name] = &SaveResult{Item: saved}
	}
	return output, nil
}

func (s *Service) saveItemForUser(db store.Querier, userID string, item *Item, isNew bool, previousShareID string) (*Item, error) {
	if userID == "" {
		return nil, fmt.Errorf("userId is required")
	}
	if item.Name == "" {
		return nil, apperr.Unprocessable("name cannot be empty")
	}
	if item.JopShareID != "" {
		share, err := LoadShare(db, item.JopShareID)
		if err != nil {
			return nil, err
		}
		if share == nil {
			return nil, apperr.Unprocessable(fmt.Sprintf("share not found: %s", item.JopShareID))
		}
	}

	t := nowMs()
	if item.ContentStorageID == 0 {
		item.ContentStorageID = 1
	}

	if isNew {
		if item.ID == "" {
			item.ID = uuidgen()
		}
		if item.MimeType == "" {
			item.MimeType = mimeFromFilename(item.Name)
		}
		if item.OwnerID == "" {
			item.OwnerID = userID
		}
		item.CreatedTime = t
		item.UpdatedTime = t
		item.ContentSize = int64(len(item.Content))
		if item.MimeType == "" {
			item.MimeType = "application/octet-stream"
		}
		if err := s.storeContent(item); err != nil {
			return nil, err
		}
		_, err := db.Exec(`INSERT INTO items (id, name, mime_type, updated_time, created_time, content, content_size, jop_id, jop_parent_id, jop_share_id, jop_type, jop_encryption_applied, jop_updated_time, owner_id, content_storage_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			item.ID, item.Name, item.MimeType, item.UpdatedTime, item.CreatedTime, item.Content, item.ContentSize,
			item.JopID, item.JopParentID, item.JopShareID, item.JopType, item.JopEncryptionApplied, item.JopUpdatedTime,
			item.OwnerID, item.ContentStorageID)
		if err != nil {
			if store.IsUniqueErr(err) {
				existing, _ := s.LoadItemByName(db, userID, item.Name)
				if existing != nil {
					return s.saveItemForUserUpdate(db, userID, item, existing)
				}
				return nil, apperr.Conflict(fmt.Sprintf("This item is already present and cannot be added again: %s", item.Name))
			}
			return nil, err
		}
		added, err := addUserItem(db, userID, item, false)
		if err != nil {
			return nil, err
		}
		_ = added
		return item, nil
	}

	return s.saveItemForUserUpdate(db, userID, item, nil)
}

func (s *Service) saveItemForUserUpdate(db store.Querier, userID string, item *Item, existing *Item) (*Item, error) {
	if existing == nil {
		var err error
		existing, err = LoadItemByID(db, item.ID)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			return nil, apperr.BadRequest("Item does not exist")
		}
	}
	previousShareID := existing.JopShareID
	previousName := existing.Name
	t := nowMs()
	item.UpdatedTime = t
	item.ContentSize = int64(len(item.Content))

	if item.MimeType == "" {
		item.MimeType = existing.MimeType
	}
	ownerID := item.OwnerID
	if ownerID == "" {
		ownerID = existing.OwnerID
	}
	if err := s.storeContent(item); err != nil {
		return nil, err
	}

	_, err := db.Exec(`UPDATE items SET name = ?, mime_type = ?, updated_time = ?, content = ?, content_size = ?, jop_id = ?, jop_parent_id = ?, jop_share_id = ?, jop_type = ?, jop_encryption_applied = ?, jop_updated_time = ?, owner_id = ?, content_storage_id = ? WHERE id = ?`,
		item.Name, item.MimeType, item.UpdatedTime, item.Content, item.ContentSize, item.JopID, item.JopParentID, item.JopShareID,
		item.JopType, item.JopEncryptionApplied, item.JopUpdatedTime, ownerID, item.ContentStorageID, item.ID)
	if err != nil {
		return nil, err
	}
	item.OwnerID = ownerID
	item.CreatedTime = existing.CreatedTime

	changeItemName := item.Name
	if changeItemName == "" {
		changeItemName = previousName
	}
	if shouldRecordChange(changeItemName) {
		if err := recordChange(db, RecordChangeOptions{
			ItemID:          item.ID,
			ItemName:        changeItemName,
			SourceUserID:    userID,
			ShareID:         item.JopShareID,
			PreviousShareID: previousShareID,
			Type:            ChangeTypeUpdate,
			ItemType:        ItemTypeItem,
		}); err != nil {
			return nil, err
		}
	}
	return item, nil
}

func addUserItem(db store.Querier, userID string, item *Item, ignoreExists bool) (bool, error) {
	if item.OwnerID != userID {
		var existingItemID string
		err := db.QueryRow("SELECT items.id FROM items INNER JOIN user_items ON user_items.item_id = items.id WHERE user_items.user_id = ? AND items.name = ? LIMIT 1", userID, item.Name).Scan(&existingItemID)
		if err == nil && existingItemID != item.ID {
			return true, nil
		}
		if err != nil && err != sql.ErrNoRows {
			return false, err
		}
	}

	t := nowMs()
	_, err := db.Exec("INSERT INTO user_items (user_id, item_id, updated_time, created_time) VALUES (?, ?, ?, ?)", userID, item.ID, t, t)
	if err != nil {
		if store.IsUniqueErr(err) {
			if ignoreExists {
				return false, nil
			}
			return false, nil
		}
		return false, err
	}
	if shouldRecordChange(item.Name) {
		if err := recordChange(db, RecordChangeOptions{
			ItemID:          item.ID,
			ItemName:        item.Name,
			SourceUserID:    userID,
			ShareID:         item.JopShareID,
			PreviousShareID: "",
			Type:            ChangeTypeCreate,
			ItemType:        ItemTypeUserItem,
		}); err != nil {
			return false, err
		}
	}
	return false, nil
}

func userItemByUserAndItem(db store.Querier, userID, itemID string) (int64, string, string, error) {
	var id int64
	var created, updated int64
	err := db.QueryRow("SELECT id, created_time, updated_time FROM user_items WHERE user_id = ? AND item_id = ? LIMIT 1", userID, itemID).Scan(&id, &created, &updated)
	if err == sql.ErrNoRows {
		return 0, "", "", nil
	}
	if err != nil {
		return 0, "", "", err
	}
	return id, "", "", nil
}

func removeUserItem(db store.Querier, userID, itemID, shareIDForChange string, recordChanges bool) error {
	id, _, _, err := userItemByUserAndItem(db, userID, itemID)
	if err != nil {
		return err
	}
	if id == 0 {
		return apperr.NotFound(fmt.Sprintf("No such user_item: %s / %s", userID, itemID))
	}
	if recordChanges {
		item, err := LoadItemByID(db, itemID)
		if err != nil {
			return err
		}
		if item != nil && shouldRecordChange(item.Name) {
			shareID := item.JopShareID
			if err := recordChange(db, RecordChangeOptions{
				ItemID:          itemID,
				ItemName:        item.Name,
				SourceUserID:    userID,
				ShareID:         shareID,
				PreviousShareID: shareID,
				Type:            ChangeTypeDelete,
				ItemType:        ItemTypeUserItem,
			}); err != nil {
				return err
			}
		}
	}
	_, err = db.Exec("DELETE FROM user_items WHERE id = ?", id)
	return err
}

func deleteUserItemsByItemIDs(db store.Querier, itemIDs []string, recordChanges bool) error {
	if len(itemIDs) == 0 {
		return nil
	}
	rows, err := db.Query("SELECT id, user_id, item_id FROM user_items WHERE item_id IN ("+store.Placeholders(len(itemIDs))+")", store.StringArgs(itemIDs)...)
	if err != nil {
		return err
	}
	type ui struct {
		ID     int64
		UserID string
		ItemID string
	}
	var list []ui
	for rows.Next() {
		var u ui
		if err := rows.Scan(&u.ID, &u.UserID, &u.ItemID); err != nil {
			rows.Close()
			return err
		}
		list = append(list, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	itemsByID := map[string]*Item{}
	itemRows, err := db.Query("SELECT "+itemBaseColumns+" FROM items WHERE id IN ("+store.Placeholders(len(itemIDs))+")", store.StringArgs(itemIDs)...)
	if err != nil {
		return err
	}
	for itemRows.Next() {
		it, err := scanItemNoContent(itemRows)
		if err != nil {
			itemRows.Close()
			return err
		}
		itemsByID[it.ID] = it
	}
	itemRows.Close()
	if err := itemRows.Err(); err != nil {
		return err
	}

	ids := make([]any, 0, len(list))
	for _, u := range list {
		item := itemsByID[u.ItemID]
		if item == nil {
			continue
		}
		if recordChanges && shouldRecordChange(item.Name) {
			shareID := item.JopShareID
			if err := recordChange(db, RecordChangeOptions{
				ItemID:          u.ItemID,
				ItemName:        item.Name,
				SourceUserID:    u.UserID,
				ShareID:         shareID,
				PreviousShareID: shareID,
				Type:            ChangeTypeDelete,
				ItemType:        ItemTypeUserItem,
			}); err != nil {
				return err
			}
		}
		ids = append(ids, u.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	_, err = db.Exec("DELETE FROM user_items WHERE id IN ("+store.Placeholders(len(ids))+")", ids...)
	return err
}

func (s *Service) DeleteItems(db store.Querier, ids []string, recordChanges bool) error {
	if len(ids) == 0 {
		return nil
	}
	shares, err := SharesByItemIDs(db, ids)
	if err != nil {
		return err
	}
	for _, share := range shares {
		if err := DeleteShare(db, share); err != nil {
			return err
		}
	}
	if err := deleteUserItemsByItemIDs(db, ids, recordChanges); err != nil {
		return err
	}
	if s.Storage != nil {
		rows, err := db.Query("SELECT id FROM items WHERE content_storage_id != ? AND id IN ("+store.Placeholders(len(ids))+")", append([]any{storage.DatabaseStorageID}, store.StringArgs(ids)...)...)
		if err != nil {
			return err
		}
		var externalIDs []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			externalIDs = append(externalIDs, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range externalIDs {
			if err := s.Storage.Delete(id); err != nil && !errors.Is(err, storage.ErrNotFound) {
				log.Printf("delete external content %s: %v", id, err)
			}
		}
	}
	if _, err := db.Exec("DELETE FROM item_resources WHERE item_id IN ("+store.Placeholders(len(ids))+")", store.StringArgs(ids)...); err != nil {
		return err
	}
	_, err = db.Exec("DELETE FROM items WHERE id IN ("+store.Placeholders(len(ids))+")", store.StringArgs(ids)...)
	return err
}

func (s *Service) DeleteForUser(db store.Querier, userID string, items []*Item, recordChanges bool) error {
	var toDelete []string
	for _, item := range items {
		if item.IsRootSharedFolder() {
			share, err := ShareByItemID(db, item.ID)
			if err != nil {
				return err
			}
			if share == nil {
				continue
			}
			su, err := ShareUserByShareAndUserID(db, share.ID, userID)
			if err != nil {
				return err
			}
			if su != nil {
				if err := DeleteShareUser(db, su); err != nil {
					return err
				}
			} else if share.OwnerID == userID {
				toDelete = append(toDelete, item.ID)
			}
		} else {
			toDelete = append(toDelete, item.ID)
		}
	}
	return s.DeleteItems(db, toDelete, recordChanges)
}

func (s *Service) DeleteAllForUser(db store.Querier, userID string) error {
	limit := 1000
	page := 1
	for {
		res, err := s.Children(db, userID, "", limit, page, "updated_time", "desc")
		if err != nil {
			return err
		}
		items := res["items"].([]map[string]any)
		if len(items) == 0 {
			return nil
		}
		ids := make([]string, 0, len(items))
		for _, it := range items {
			ids = append(ids, it["id"].(string))
		}
		if err := s.DeleteItems(db, ids, true); err != nil {
			return err
		}
		if len(items) < limit {
			return nil
		}
	}
}

func (s *Service) syncItemShareAccess(db store.Querier, item *Item, previousShareID, actorUserID string) error {
	if previousShareID != "" && previousShareID != item.JopShareID {
		prev, err := LoadShare(db, previousShareID)
		if err != nil {
			return err
		}
		if prev != nil {
			ids, err := AllShareUserIDs(db, prev)
			if err != nil {
				return err
			}
			for _, uid := range ids {
				if uid == actorUserID {
					continue
				}
				err := removeUserItem(db, uid, item.ID, item.JopShareID, true)
				if err != nil && apperr.HTTPCode(err) != 404 {
					return err
				}
			}
		}
	}
	if item.JopShareID != "" {
		share, err := LoadShare(db, item.JopShareID)
		if err != nil {
			return err
		}
		if share == nil {
			return nil
		}
		ids, err := AllShareUserIDs(db, share)
		if err != nil {
			return err
		}
		for _, uid := range ids {
			exists, err := s.UserHasItem(db, uid, item.ID)
			if err != nil {
				return err
			}
			if exists {
				continue
			}
			if _, err := addUserItem(db, uid, item, true); err != nil {
				return err
			}
		}
	}
	if err := s.fixItemOwnerAfterShareChange(db, item, actorUserID); err != nil {
		return err
	}
	return nil
}

func (s *Service) fixItemOwnerAfterShareChange(db store.Querier, item *Item, actorUserID string) error {
	rows, err := db.Query("SELECT user_id FROM user_items WHERE item_id = ?", item.ID)
	if err != nil {
		return err
	}
	var userIDs []string
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			rows.Close()
			return err
		}
		userIDs = append(userIDs, uid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(userIDs) == 0 || stringsContains(userIDs, item.OwnerID) {
		return nil
	}
	newOwnerID := ""
	if stringsContains(userIDs, actorUserID) {
		newOwnerID = actorUserID
	} else if item.JopShareID != "" {
		share, err := LoadShare(db, item.JopShareID)
		if err != nil {
			return err
		}
		if share != nil && stringsContains(userIDs, share.OwnerID) {
			newOwnerID = share.OwnerID
		}
	}
	if newOwnerID == "" {
		newOwnerID = userIDs[0]
	}
	_, err = db.Exec("UPDATE items SET owner_id = ? WHERE id = ?", newOwnerID, item.ID)
	return err
}
