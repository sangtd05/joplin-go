package model

import (
	"database/sql"
	"strings"

	"joplin-go/internal/apperr"
	"joplin-go/internal/store"
)

type RecordChangeOptions struct {
	ItemID          string
	ItemName        string
	SourceUserID    string
	ShareID         string
	PreviousShareID string
	Type            int
	ItemType        int
}

func recordChange(db store.Querier, opts RecordChangeOptions) error {
	var userIds []string
	if opts.Type == ChangeTypeUpdate {
		if opts.ShareID != "" {
			share, err := LoadShare(db, opts.ShareID)
			if err != nil {
				return err
			}
			if share != nil {
				ids, err := AllShareUserIDs(db, share)
				if err != nil {
					return err
				}
				userIds = ids
			}
		}
		if len(userIds) == 0 {
			userIds = []string{opts.SourceUserID}
		} else if !stringsContains(userIds, opts.SourceUserID) {
			userIds = append(userIds, opts.SourceUserID)
		}
	} else {
		userIds = []string{opts.SourceUserID}
	}

	t := nowMs()
	for _, uid := range userIds {
		_, err := db.Exec(`INSERT INTO changes_2 (id, item_id, user_id, item_name, previous_share_id, item_type, type, updated_time, created_time) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			uuidgen(), opts.ItemID, uid, opts.ItemName, opts.PreviousShareID, opts.ItemType, opts.Type, t, t)
		if err != nil {
			return err
		}
	}
	return nil
}

func loadChangeByID(db store.Querier, id string) (*Change, error) {
	ch := &Change{}
	err := db.QueryRow(`SELECT counter, id, item_id, item_name, previous_share_id, item_type, type, updated_time, created_time, user_id FROM changes_2 WHERE id = ?`, id).
		Scan(&ch.Counter, &ch.ID, &ch.ItemID, &ch.ItemName, &ch.PreviousShareID, &ch.ItemType, &ch.Type, &ch.UpdatedTime, &ch.CreatedTime, &ch.UserID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ch, nil
}

func compressChanges(changes []Change) []Change {
	itemChanges := map[string]Change{}
	var itemOrder []string
	itemUniqueUpdates := map[string][]Change{}
	itemLastUpdateShare := map[string]string{}

	for _, change := range changes {
		itemID := change.ItemID
		previous, hasPrevious := itemChanges[itemID]

		if change.Type == ChangeTypeUpdate {
			shareID := change.PreviousShareID
			uniqueUpdates, hasUnique := itemUniqueUpdates[itemID]
			if hasUnique {
				lastShareID := itemLastUpdateShare[itemID]
				if lastShareID == shareID {
					uniqueUpdates[len(uniqueUpdates)-1] = change
					itemUniqueUpdates[itemID] = uniqueUpdates
				} else {
					itemUniqueUpdates[itemID] = append(uniqueUpdates, change)
					itemLastUpdateShare[itemID] = shareID
				}
			} else {
				itemUniqueUpdates[itemID] = []Change{change}
				itemLastUpdateShare[itemID] = shareID
			}
		}

		if hasPrevious {
			if previous.Type == ChangeTypeCreate && change.Type == ChangeTypeUpdate {
				continue
			}
			if previous.Type == ChangeTypeCreate && change.Type == ChangeTypeDelete {
				itemChanges[itemID] = change
			}
			if previous.Type == ChangeTypeUpdate && change.Type == ChangeTypeUpdate {
				itemChanges[itemID] = change
			}
			if previous.Type == ChangeTypeUpdate && change.Type == ChangeTypeDelete {
				itemChanges[itemID] = change
			}
			if previous.Type == ChangeTypeDelete && change.Type == ChangeTypeCreate {
				itemChanges[itemID] = change
			}
		} else {
			itemChanges[itemID] = change
			itemOrder = append(itemOrder, itemID)
		}
	}

	var out []Change
	for _, itemID := range itemOrder {
		change := itemChanges[itemID]
		if change.Type == ChangeTypeUpdate {
			out = append(out, itemUniqueUpdates[itemID]...)
		} else {
			out = append(out, change)
		}
	}

	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j-1].Counter > out[j].Counter; j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

func removeDeletedChanges(db store.Querier, changes []Change) ([]Change, error) {
	var out []Change
	items := map[string]bool{}
	for _, ch := range changes {
		if _, ok := items[ch.ItemID]; ok {
			continue
		}
		var id string
		err := db.QueryRow("SELECT id FROM items WHERE id = ?", ch.ItemID).Scan(&id)
		if err == sql.ErrNoRows {
			items[ch.ItemID] = false
			continue
		}
		if err != nil {
			return nil, err
		}
		items[ch.ItemID] = true
	}
	for _, ch := range changes {
		exists, ok := items[ch.ItemID]
		if !ok {
			exists = false
		}
		if !exists && ch.Type != ChangeTypeDelete {
			continue
		}
		out = append(out, ch)
	}
	return out, nil
}

func (s *Service) DeltaChanges(db store.Querier, userID, cursor string, limit int) (map[string]any, error) {
	fromCounter := int64(-1)
	if cursor != "" {
		ch, err := loadChangeByID(db, cursor)
		if err != nil {
			return nil, err
		}
		if ch == nil {
			return nil, apperr.ResyncRequired()
		}
		fromCounter = ch.Counter
	}

	rows, err := db.Query(`SELECT counter, id, item_id, item_name, previous_share_id, item_type, type, updated_time, created_time, user_id FROM changes_2 WHERE counter > ? AND user_id = ? ORDER BY counter ASC LIMIT ?`, fromCounter, userID, limit)
	if err != nil {
		return nil, err
	}
	var changes []Change
	for rows.Next() {
		ch := Change{}
		if err := rows.Scan(&ch.Counter, &ch.ID, &ch.ItemID, &ch.ItemName, &ch.PreviousShareID, &ch.ItemType, &ch.Type, &ch.UpdatedTime, &ch.CreatedTime, &ch.UserID); err != nil {
			rows.Close()
			return nil, err
		}
		changes = append(changes, ch)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	compressed := compressChanges(changes)
	processed, err := removeDeletedChanges(db, compressed)
	if err != nil {
		return nil, err
	}

	jopUpdated := map[string]int64{}
	for _, ch := range processed {
		if _, ok := jopUpdated[ch.ItemID]; ok {
			continue
		}
		var t int64
		err := db.QueryRow("SELECT jop_updated_time FROM items WHERE id = ?", ch.ItemID).Scan(&t)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		jopUpdated[ch.ItemID] = t
	}

	items := make([]map[string]any, 0, len(processed))
	for _, ch := range processed {
		m := map[string]any{
			"id":                ch.ID,
			"item_id":           ch.ItemID,
			"item_name":         ch.ItemName,
			"previous_share_id": ch.PreviousShareID,
			"type":              ch.Type,
			"updated_time":      ch.UpdatedTime,
		}
		if t, ok := jopUpdated[ch.ItemID]; ok {
			m["jop_updated_time"] = t
		}
		items = append(items, m)
	}

	outCursor := cursor
	if len(changes) > 0 {
		outCursor = changes[len(changes)-1].ID
	}

	return map[string]any{
		"items":    items,
		"cursor":   outCursor,
		"has_more": len(changes) >= limit,
	}, nil
}

func isLockChange(name string) bool {
	return strings.HasPrefix(name, "locks/")
}

func (s *Service) CompressOldChanges(db store.Querier, cutOffTime int64) (int64, error) {
	const batchLimit = 1000
	doneItems := map[string]bool{}
	var totalDeleted int64

	for {
		rows, err := db.Query(`SELECT item_id, MAX(created_time) FROM changes_2 WHERE type = ? AND created_time < ? GROUP BY item_id HAVING COUNT(DISTINCT created_time) > 1 ORDER BY COUNT(*) DESC LIMIT ?`, ChangeTypeUpdate, cutOffTime, batchLimit)
		if err != nil {
			return totalDeleted, err
		}
		type itemMax struct {
			itemID     string
			maxCreated int64
		}
		var batch []itemMax
		for rows.Next() {
			var m itemMax
			if err := rows.Scan(&m.itemID, &m.maxCreated); err != nil {
				rows.Close()
				return totalDeleted, err
			}
			batch = append(batch, m)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return totalDeleted, err
		}
		if len(batch) == 0 {
			break
		}
		for _, m := range batch {
			if doneItems[m.itemID] {
				continue
			}
			res, err := db.Exec(`DELETE FROM changes_2 WHERE type = ? AND created_time < ? AND created_time < ? AND item_id = ?`, ChangeTypeUpdate, cutOffTime, m.maxCreated, m.itemID)
			if err != nil {
				return totalDeleted, err
			}
			n, _ := res.RowsAffected()
			totalDeleted += n
			doneItems[m.itemID] = true
		}
	}
	return totalDeleted, nil
}
