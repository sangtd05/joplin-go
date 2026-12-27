package joplin

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	typeNote      = 1
	typeFolder    = 2
	typeResource  = 4
	typeTag       = 5
	typeNoteTag   = 6
	typeMasterKey = 9
	typeRevision  = 13
)

var joplinFieldNames = map[int][]string{
	typeNote: {
		"id", "parent_id", "title", "body", "created_time", "updated_time", "is_conflict",
		"latitude", "longitude", "altitude", "author", "source_url", "is_todo", "todo_due",
		"todo_completed", "source", "source_application", "application_data", "order",
		"user_created_time", "user_updated_time", "encryption_cipher_text", "encryption_applied",
		"markup_language", "is_shared", "share_id", "conflict_original_id", "master_key_id",
		"user_data", "deleted_time", "is_locked", "extracted_resource_ids",
	},
	typeFolder: {
		"id", "title", "created_time", "updated_time", "user_created_time", "user_updated_time",
		"encryption_cipher_text", "encryption_applied", "parent_id", "deleted_time", "is_shared",
		"share_id", "user_data", "master_key_id", "icon",
	},
	typeResource: {
		"id", "title", "mime", "filename", "created_time", "updated_time", "user_created_time",
		"user_updated_time", "file_extension", "encryption_cipher_text", "encryption_applied",
		"encryption_blob_encrypted", "size", "share_id", "is_shared", "master_key_id",
		"user_data", "blob_updated_time", "ocr_text", "ocr_details", "ocr_status", "ocr_error",
		"ocr_driver_id", "is_locked",
	},
	typeTag: {
		"id", "title", "created_time", "updated_time", "user_created_time", "user_updated_time",
		"encryption_cipher_text", "encryption_applied", "is_shared", "parent_id", "user_data",
		"share_id", "master_key_id",
	},
	typeNoteTag: {
		"id", "note_id", "tag_id", "created_time", "updated_time", "user_created_time",
		"user_updated_time", "encryption_cipher_text", "encryption_applied", "is_shared", "user_data",
	},
	typeMasterKey: {
		"id", "created_time", "updated_time", "user_created_time", "user_updated_time",
		"encryption_cipher_text", "encryption_applied", "user_data",
	},
	typeRevision: {
		"id", "parent_id", "item_id", "item_type", "item_updated_time", "title_diff", "body_diff",
		"metadata_diff", "encryption_cipher_text", "encryption_applied", "encryption_blob_encrypted",
		"share_id", "master_key_id", "created_time", "updated_time", "user_created_time",
		"user_updated_time", "user_data", "is_locked",
	},
}

var timestampFields = map[string]bool{
	"created_time": true, "updated_time": true, "sync_time": true,
	"user_updated_time": true, "user_created_time": true,
}

func isKnownJoplinField(itemType int, key string) bool {
	if key == "type_" {
		return true
	}
	for _, f := range joplinFieldNames[itemType] {
		if f == key {
			return true
		}
	}
	return false
}

func toInt64(v any) int64 {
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

func toInt(v any) int {
	n := toInt64(v)
	if n > math.MaxInt || n < math.MinInt {
		return 0
	}
	return int(n)
}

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

func serializeFormat(propName string, propValue any) string {
	if timestampFields[propName] {
		ms := toInt64(propValue)
		if ms == 0 {
			return ""
		}
		return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000") + "Z"
	}
	if propName == "title_diff" || propName == "body_diff" {
		if propValue == nil || valueToString(propValue) == "" {
			return ""
		}
		b, err := json.Marshal(propValue)
		if err != nil {
			return valueToString(propValue)
		}
		return string(b)
	}
	s := valueToString(propValue)
	if propName == "body" {
		return s
	}
	s = strings.ReplaceAll(s, `\n`, `\\n`)
	s = strings.ReplaceAll(s, `\r`, `\\r`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	return s
}

func SerializeJoplinItem(item map[string]any) string {
	itemType := toInt(item["type_"])
	fields := joplinFieldNames[itemType]
	if fields == nil {
		fields = joplinFieldNames[typeNote]
	}

	var parts []string
	if title, ok := item["title"].(string); ok {
		parts = append(parts, title)
	}
	if body, ok := item["body"].(string); ok && body != "" {
		parts = append(parts, body)
	}

	var props []string
	for _, key := range fields {
		if key == "title" || key == "body" {
			continue
		}
		props = append(props, fmt.Sprintf("%s: %s", key, serializeFormat(key, item[key])))
	}
	props = append(props, fmt.Sprintf("type_: %d", itemType))
	if len(props) > 0 {
		parts = append(parts, strings.Join(props, "\n"))
	}
	return strings.Join(parts, "\n\n")
}

func unserializeString(s string) string {
	s = strings.ReplaceAll(s, `\n`, "\n")
	s = strings.ReplaceAll(s, `\r`, "\r")
	s = strings.ReplaceAll(s, "\\\n", `\n`)
	s = strings.ReplaceAll(s, "\\\r", `\r`)
	return s
}

var idFormatRegexp = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

func UnserializeJoplinItem(content string) (map[string]any, error) {
	lines := strings.Split(content, "\n")
	raw := map[string]string{}
	var body []string

	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			body = lines[:i]
			break
		}
		p := strings.Index(line, ":")
		if p < 0 {
			return nil, fmt.Errorf("Invalid property format: %s", line)
		}
		key := strings.TrimSpace(line[:p])
		value := strings.TrimSpace(line[p+1:])
		raw[key] = value
	}

	typeStr, ok := raw["type_"]
	if !ok {
		return nil, fmt.Errorf("Missing required property: type_")
	}
	itemType, err := strconv.Atoi(strings.TrimSpace(typeStr))
	if err != nil {
		return nil, fmt.Errorf("Invalid type_: %s", typeStr)
	}

	out := map[string]any{}
	out["type_"] = itemType

	if len(body) > 0 {
		out["title"] = body[0]
	}
	if itemType == typeNote {
		rest := body
		if len(rest) >= 2 {
			rest = rest[2:]
		} else {
			rest = nil
		}
		out["body"] = strings.Join(rest, "\n")
	}

	for k, v := range raw {
		if k == "type_" {
			continue
		}
		if k == "title" || (itemType == typeNote && k == "body") {
			continue
		}
		out[k] = v
	}

	filtered := map[string]any{"type_": itemType}
	if t, has := out["title"]; has {
		filtered["title"] = t
	}
	if b, has := out["body"]; has && itemType == typeNote {
		filtered["body"] = b
	}
	for k, v := range out {
		if k == "type_" || k == "title" || k == "body" {
			continue
		}
		if !isKnownJoplinField(itemType, k) {
			continue
		}
		sv := valueToString(v)
		filtered[k] = sv
	}

	if v, has := filtered["is_locked"]; has && v == "" {
		delete(filtered, "is_locked")
	}

	if id, has := filtered["id"]; has {
		if s, ok := id.(string); ok && s != "" && !idFormatRegexp.MatchString(s) {
			return nil, fmt.Errorf("Invalid item ID format: %q", s)
		}
	}
	if fe, has := filtered["file_extension"]; has {
		if s, ok := fe.(string); ok && (strings.ContainsAny(s, `/\`) || strings.Contains(s, "..")) {
			return nil, fmt.Errorf("Invalid file extension: %q", s)
		}
	}

	for k, v := range filtered {
		if k == "title" || k == "body" || k == "type_" {
			continue
		}
		if strings.HasSuffix(k, "_") {
			continue
		}
		sv, isStr := v.(string)
		if !isStr {
			continue
		}
		switch k {
		case "latitude", "longitude", "altitude":
			places := 8
			if k == "altitude" {
				places = 4
			}
			f, _ := strconv.ParseFloat(strings.TrimSpace(sv), 64)
			filtered[k] = strconv.FormatFloat(f, 'f', places, 64)
		case "created_time", "updated_time", "user_created_time", "user_updated_time":
			if sv == "" {
				filtered[k] = int64(0)
				continue
			}
			t, err := parseJoplinTime(sv)
			if err == nil {
				filtered[k] = t
			} else {
				filtered[k] = int64(0)
			}
		default:
			filtered[k] = unserializeString(sv)
		}
	}

	if _, has := filtered["encryption_cipher_text"]; has {
		if s, _ := filtered["encryption_cipher_text"].(string); s != "" {
			if itemType == typeNote || itemType == typeFolder || itemType == typeTag {
				filtered["is_shared"] = "0"
			}
		}
	}

	return filtered, nil
}

func parseJoplinTime(s string) (int64, error) {
	layouts := []string{
		"2006-01-02T15:04:05.000Z",
		"2006-01-02T15:04:05.000Z07:00",
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05Z07:00",
		time.RFC3339Nano,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixMilli(), nil
		}
	}
	return 0, fmt.Errorf("invalid time: %s", s)
}

var resourceURLRegexp = regexp.MustCompile(`^(joplin://|:/)([0-9a-zA-Z]{32})(|#[^\s]*)(|\s".*?")$`)

func parseResourceURL(target string) string {
	m := resourceURLRegexp.FindStringSubmatch(target)
	if m == nil {
		return ""
	}
	return m[2]
}

func findLinkTargets(text, opener string, closer byte) []string {
	var out []string
	index := 0
	for {
		i := strings.Index(text[index:], opener)
		if i < 0 {
			break
		}
		i += index
		end := i + len(opener)
		for end < len(text) && text[end] != closer && text[end] != '\n' && text[end] != '\r' {
			end++
		}
		isClosed := false
		if closer != 0 {
			isClosed = end < len(text) && text[end] == closer
		} else {
			isClosed = end == len(text) || text[end] == '\n'
		}
		if isClosed {
			out = append(out, text[i+len(opener):end])
			index = end + 1
		} else {
			index = end
		}
	}
	return out
}

func findHtmlResourceIDs(text, tagName, attrName string) []string {
	var out []string
	tagRegex := regexp.MustCompile(`(?i)<` + tagName)
	attrRegex := regexp.MustCompile(`(?i)` + attrName + `=["']:/([a-zA-Z0-9]{32})["']`)
	tags := tagRegex.FindAllStringIndex(text, -1)
	for _, tag := range tags {
		attr := attrRegex.FindStringSubmatchIndex(text[tag[1]:])
		if attr == nil {
			continue
		}
		attrStart := tag[1] + attr[0]
		end := strings.Index(text[attrStart:], ">")
		if end < 0 {
			break
		}
		out = append(out, text[tag[1]+attr[2]:tag[1]+attr[3]])
	}
	return out
}

func LinkedResourceIDs(body string) []string {
	if len(body) <= 32 {
		return nil
	}
	var ids []string
	targets := append(findLinkTargets(body, "](", ')'), findLinkTargets(body, "]:", 0)...)
	for _, target := range targets {
		if id := parseResourceURL(strings.TrimSpace(target)); id != "" {
			ids = append(ids, id)
		}
	}
	ids = append(ids, findHtmlResourceIDs(body, "img", "src")...)
	ids = append(ids, findHtmlResourceIDs(body, "a", "href")...)
	return uniqueStrings(ids)
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
