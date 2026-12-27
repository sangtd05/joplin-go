package model

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"joplin-go/internal/store"
)

func KVValue(db store.Querier, key string) (string, bool, error) {
	var value string
	err := db.QueryRow("SELECT `value` FROM key_values WHERE `key` = ? LIMIT 1", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func KVSet(db store.Querier, key, value string) error {
	if _, err := db.Exec("DELETE FROM key_values WHERE `key` = ?", key); err != nil {
		return err
	}
	typ := 2
	if isNumericString(value) {
		typ = 1
	}
	_, err := db.Exec("INSERT INTO key_values (`key`, type, value) VALUES (?, ?, ?)", key, typ, value)
	return err
}

func isNumericString(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func KVDelete(db store.Querier, key string) error {
	_, err := db.Exec("DELETE FROM key_values WHERE `key` = ?", key)
	return err
}

func KVDeleteAll(db store.Querier) error {
	_, err := db.Exec("DELETE FROM key_values")
	return err
}

func (s *Service) kvReadThenWrite(key string, fn func(current string, exists bool) (string, error)) error {
	return s.WithTx(func(tx *sql.Tx) error {
		var current sql.NullString
		err := tx.QueryRow("SELECT `value` FROM key_values WHERE `key` = ? FOR UPDATE", key).Scan(&current)
		exists := true
		if err == sql.ErrNoRows {
			exists = false
		} else if err != nil {
			return err
		}
		newValue, err := fn(current.String, exists)
		if err != nil {
			return err
		}
		if exists {
			_, err = tx.Exec("UPDATE key_values SET `value` = ? WHERE `key` = ?", newValue, key)
			return err
		}
		typ := 2
		if isNumericString(newValue) {
			typ = 1
		}
		_, err = tx.Exec("INSERT INTO key_values (`key`, type, value) VALUES (?, ?, ?)", key, typ, newValue)
		return err
	})
}

func encodeCursorPagination(limit int, page int, orderBy, orderDir string) string {
	payload := map[string]any{
		"limit": limit,
		"order": []map[string]string{{"by": orderBy, "dir": orderDir}},
		"page":  page,
	}
	b, _ := json.Marshal(payload)
	return base64.StdEncoding.EncodeToString(b)
}
