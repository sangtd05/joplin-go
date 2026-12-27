package model

import (
	"encoding/json"
	"fmt"
	"strings"

	"joplin-go/internal/joplin"
	"joplin-go/internal/store"
)

func (it *Item) ToJoplinItem() (map[string]any, error) {
	if it.JopType <= 0 {
		return nil, fmt.Errorf("Not a Joplin item: %s", it.ID)
	}
	if len(it.Content) == 0 {
		return nil, fmt.Errorf("Item content is missing")
	}
	item := map[string]any{}
	dec := json.NewDecoder(strings.NewReader(string(it.Content)))
	dec.UseNumber()
	if err := dec.Decode(&item); err != nil {
		return nil, err
	}
	item["id"] = it.JopID
	item["parent_id"] = it.JopParentID
	item["share_id"] = it.JopShareID
	item["type_"] = it.JopType
	item["encryption_applied"] = it.JopEncryptionApplied
	updatedTime := it.JopUpdatedTime
	if updatedTime == 0 && it.JopType == ModelTypeRevision {
		updatedTime = toInt64(item["item_updated_time"])
		if updatedTime == 0 {
			updatedTime = toInt64(item["user_updated_time"])
		}
		if item["created_time"] == nil {
			item["created_time"] = updatedTime
		}
	}
	item["updated_time"] = updatedTime
	if (it.JopType == ModelTypeNote || it.JopType == ModelTypeFolder) && item["deleted_time"] == nil {
		item["deleted_time"] = 0
	}
	return item, nil
}

func (it *Item) SerializedContent() ([]byte, error) {
	if it.JopType > 0 {
		jm, err := it.ToJoplinItem()
		if err != nil {
			return nil, err
		}
		return []byte(joplin.SerializeJoplinItem(jm)), nil
	}
	return it.Content, nil
}

func (s *Service) LoadItemWithContentByName(db store.Querier, userID, name string) (*Item, error) {
	items, err := s.LoadItemsByNames(db, []string{userID}, []string{name}, true)
	if err != nil {
		return nil, err
	}
	return s.MostRecentlyUpdated(db, items)
}

func (s *Service) ItemsByShareID(db store.Querier, shareID string) ([]*Item, error) {
	rows, err := db.Query("SELECT "+itemBaseColumns+" FROM items WHERE jop_share_id = ?", shareID)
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

func (s *Service) ItemResourceIDs(db store.Querier, itemID string) ([]string, error) {
	rows, err := db.Query("SELECT resource_id FROM item_resources WHERE item_id = ?", itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Service) ItemIDsByResourceID(db store.Querier, resourceID string) ([]string, error) {
	rows, err := db.Query("SELECT item_id FROM item_resources WHERE resource_id = ?", resourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (it *Item) IsInTrash() bool {
	if it.JopType != ModelTypeNote && it.JopType != ModelTypeFolder {
		return false
	}
	jm, err := it.ToJoplinItem()
	if err != nil {
		return false
	}
	return toInt64(jm["deleted_time"]) != 0
}
