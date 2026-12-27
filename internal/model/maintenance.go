package model

import (
	"database/sql"
	"joplin-go/internal/store"
	"strconv"
)

const (
	totalSizesCounterKey = "ItemModel::updateTotalSizes::latestProcessedCounter"
	totalSizesBatchSize  = 1000
	orphanItemsBatchSize = 10000
)

func (s *Service) CalculateUserTotalSize(db store.Querier, userID string) (int64, error) {
	var total sql.NullInt64
	err := db.QueryRow("SELECT SUM(items.content_size) FROM items INNER JOIN user_items ON user_items.item_id = items.id WHERE user_items.user_id = ?", userID).Scan(&total)
	if err != nil {
		return 0, err
	}
	if total.Valid {
		return total.Int64, nil
	}
	return 0, nil
}

func (s *Service) UpdateTotalSizes(db store.Querier) error {
	latest := int64(0)
	if v, ok, err := KVValue(db, totalSizesCounterKey); err != nil {
		return err
	} else if ok && v != "" {
		if n, perr := strconv.ParseInt(v, 10, 64); perr == nil {
			latest = n
		}
	}

	doneUsers := map[string]bool{}
	type userTotal struct {
		id    string
		total int64
	}

	for {
		rows, err := db.Query("SELECT counter, item_id, user_id FROM changes_2 WHERE counter > ? ORDER BY counter ASC LIMIT ?", latest, totalSizesBatchSize)
		if err != nil {
			return err
		}
		type changeRow struct {
			counter int64
			itemID  string
			userID  string
		}
		var batch []changeRow
		for rows.Next() {
			var r changeRow
			if err := rows.Scan(&r.counter, &r.itemID, &r.userID); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(batch) == 0 {
			break
		}

		lastCounter := batch[len(batch)-1].counter
		itemIDs := make([]string, 0, len(batch))
		userIDs := make([]string, 0, len(batch))
		for _, r := range batch {
			itemIDs = append(itemIDs, r.itemID)
			userIDs = append(userIDs, r.userID)
		}
		itemIDs = uniqueStrings(itemIDs)

		for i := 0; i < len(itemIDs); i += 500 {
			end := i + 500
			if end > len(itemIDs) {
				end = len(itemIDs)
			}
			chunk := itemIDs[i:end]
			uiRows, err := db.Query("SELECT DISTINCT user_id FROM user_items WHERE item_id IN ("+store.Placeholders(len(chunk))+")", store.StringArgs(chunk)...)
			if err != nil {
				return err
			}
			for uiRows.Next() {
				var uid string
				if err := uiRows.Scan(&uid); err != nil {
					uiRows.Close()
					return err
				}
				userIDs = append(userIDs, uid)
			}
			uiRows.Close()
			if err := uiRows.Err(); err != nil {
				return err
			}
		}
		userIDs = uniqueStrings(userIDs)

		existingUsers := map[string]bool{}
		for i := 0; i < len(userIDs); i += 500 {
			end := i + 500
			if end > len(userIDs) {
				end = len(userIDs)
			}
			chunk := userIDs[i:end]
			uRows, err := db.Query("SELECT id FROM users WHERE id IN ("+store.Placeholders(len(chunk))+")", store.StringArgs(chunk)...)
			if err != nil {
				return err
			}
			for uRows.Next() {
				var id string
				if err := uRows.Scan(&id); err != nil {
					uRows.Close()
					return err
				}
				existingUsers[id] = true
			}
			uRows.Close()
			if err := uRows.Err(); err != nil {
				return err
			}
		}

		var totals []userTotal
		for _, uid := range userIDs {
			if doneUsers[uid] || !existingUsers[uid] {
				continue
			}
			doneUsers[uid] = true
			total, err := s.CalculateUserTotalSize(db, uid)
			if err != nil {
				return err
			}
			totals = append(totals, userTotal{id: uid, total: total})
		}

		err = s.WithTx(func(tx *sql.Tx) error {
			now := nowMs()
			for _, row := range totals {
				if _, err := tx.Exec("UPDATE users SET total_item_size = ?, updated_time = ? WHERE id = ?", row.total, now, row.id); err != nil {
					return err
				}
			}
			return KVSet(tx, totalSizesCounterKey, strconv.FormatInt(lastCounter, 10))
		})
		if err != nil {
			return err
		}
		latest = lastCounter
		if len(batch) < totalSizesBatchSize {
			break
		}
	}
	return nil
}

func (s *Service) ProcessOrphanedItems(db store.Querier, batchSize int) (int, int, error) {
	if batchSize <= 0 {
		batchSize = orphanItemsBatchSize
	}
	deletedCount := 0
	restoredCount := 0
	lastID := ""

	for {
		rows, err := db.Query("SELECT id FROM items WHERE id > ? ORDER BY id ASC LIMIT ?", lastID, batchSize)
		if err != nil {
			return deletedCount, restoredCount, err
		}
		var itemIDs []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return deletedCount, restoredCount, err
			}
			itemIDs = append(itemIDs, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return deletedCount, restoredCount, err
		}
		if len(itemIDs) == 0 {
			break
		}
		lastID = itemIDs[len(itemIDs)-1]

		hasUserItem := map[string]bool{}
		for i := 0; i < len(itemIDs); i += 500 {
			end := i + 500
			if end > len(itemIDs) {
				end = len(itemIDs)
			}
			chunk := itemIDs[i:end]
			uiRows, err := db.Query("SELECT DISTINCT item_id FROM user_items WHERE item_id IN ("+store.Placeholders(len(chunk))+")", store.StringArgs(chunk)...)
			if err != nil {
				return deletedCount, restoredCount, err
			}
			for uiRows.Next() {
				var id string
				if err := uiRows.Scan(&id); err != nil {
					uiRows.Close()
					return deletedCount, restoredCount, err
				}
				hasUserItem[id] = true
			}
			uiRows.Close()
			if err := uiRows.Err(); err != nil {
				return deletedCount, restoredCount, err
			}
		}

		var orphanIDs []string
		for _, id := range itemIDs {
			if !hasUserItem[id] {
				orphanIDs = append(orphanIDs, id)
			}
		}
		if len(orphanIDs) == 0 {
			continue
		}

		var orphanItems []*Item
		for i := 0; i < len(orphanIDs); i += 500 {
			end := i + 500
			if end > len(orphanIDs) {
				end = len(orphanIDs)
			}
			chunk := orphanIDs[i:end]
			iRows, err := db.Query("SELECT "+itemBaseColumns+" FROM items WHERE id IN ("+store.Placeholders(len(chunk))+")", store.StringArgs(chunk)...)
			if err != nil {
				return deletedCount, restoredCount, err
			}
			for iRows.Next() {
				it, err := scanItemNoContent(iRows)
				if err != nil {
					iRows.Close()
					return deletedCount, restoredCount, err
				}
				orphanItems = append(orphanItems, it)
			}
			iRows.Close()
			if err := iRows.Err(); err != nil {
				return deletedCount, restoredCount, err
			}
		}
		if len(orphanItems) == 0 {
			continue
		}

		ownerIDs := make([]string, 0, len(orphanItems))
		for _, it := range orphanItems {
			ownerIDs = append(ownerIDs, it.OwnerID)
		}
		ownerIDs = uniqueStrings(ownerIDs)
		existingOwners := map[string]bool{}
		for i := 0; i < len(ownerIDs); i += 500 {
			end := i + 500
			if end > len(ownerIDs) {
				end = len(ownerIDs)
			}
			chunk := ownerIDs[i:end]
			uRows, err := db.Query("SELECT id FROM users WHERE id IN ("+store.Placeholders(len(chunk))+")", store.StringArgs(chunk)...)
			if err != nil {
				return deletedCount, restoredCount, err
			}
			for uRows.Next() {
				var id string
				if err := uRows.Scan(&id); err != nil {
					uRows.Close()
					return deletedCount, restoredCount, err
				}
				existingOwners[id] = true
			}
			uRows.Close()
			if err := uRows.Err(); err != nil {
				return deletedCount, restoredCount, err
			}
		}

		var toDelete []string
		var toRestore []*Item
		for _, it := range orphanItems {
			if existingOwners[it.OwnerID] {
				toRestore = append(toRestore, it)
			} else {
				toDelete = append(toDelete, it.ID)
			}
		}

		err = s.WithTx(func(tx *sql.Tx) error {
			if len(toDelete) > 0 {
				if err := s.DeleteItems(tx, toDelete, false); err != nil {
					return err
				}
			}
			for _, it := range toRestore {
				if _, err := addUserItem(tx, it.OwnerID, it, true); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return deletedCount, restoredCount, err
		}
		deletedCount += len(toDelete)
		restoredCount += len(toRestore)
	}
	return deletedCount, restoredCount, nil
}
