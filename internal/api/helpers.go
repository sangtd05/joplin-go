package api

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"joplin-go/internal/model"
)

func valueToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case bool:
		if t {
			return "true"
		}
		return "false"
	}
	return fmt.Sprint(v)
}

func trimSlashes(s string) string {
	return strings.Trim(s, "/")
}

func itemApiOutput(it *model.Item) map[string]any {
	return map[string]any{
		"id":           it.ID,
		"name":         it.Name,
		"updated_time": it.UpdatedTime,
		"created_time": it.CreatedTime,
	}
}

var extractNameRegex = regexp.MustCompile(`^root:/(.*):$`)

func pathToName(path string) string {
	if path == "root" {
		return ""
	}
	if m := extractNameRegex.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	return path
}

func userApiOutput(u *model.User) map[string]any {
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

func apiToInt(v any) int {
	n := apiToInt64(v)
	if n > math.MaxInt || n < math.MinInt {
		return 0
	}
	return int(n)
}

func apiToInt64(v any) int64 {
	switch t := v.(type) {
	case int:
		return int64(t)
	case int64:
		return t
	case float64:
		return int64(t)
	case json.Number:
		n, _ := t.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	}
	return 0
}

func apiNowMs() int64 { return time.Now().UnixMilli() }
