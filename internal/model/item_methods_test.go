package model

import (
	"strings"
	"testing"
)

func TestLegacyRevisionContentFallback(t *testing.T) {
	it := &Item{
		JopID:   "0123456789abcdef0123456789abcdef",
		JopType: ModelTypeRevision,
		Content: []byte(`{"item_updated_time":1611875430054,"user_updated_time":1611875430054,"title_diff":[],"body_diff":[]}`),
	}
	jop, err := it.ToJoplinItem()
	if err != nil {
		t.Fatal(err)
	}
	if toInt64(jop["updated_time"]) != 1611875430054 || toInt64(jop["created_time"]) != 1611875430054 {
		t.Fatalf("fallback timestamps = %v / %v", jop["updated_time"], jop["created_time"])
	}
	content, err := it.SerializedContent()
	if err != nil {
		t.Fatal(err)
	}
	s := string(content)
	if !strings.Contains(s, "updated_time: 2021-01-28T23:10:30.054Z") || !strings.Contains(s, "created_time: 2021-01-28T23:10:30.054Z") {
		t.Fatalf("serialized legacy revision:\n%s", s)
	}
}
