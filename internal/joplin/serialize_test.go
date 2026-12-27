package joplin

import (
	"encoding/json"
	"strings"
	"testing"
)

const sampleNoteSerialized = `Title

Body

id: b39dadd7a63742bebf3125fd2a9286d4
parent_id: 000000000000000000000000000000F1
created_time: 2020-10-15T10:34:16.044Z
updated_time: 2021-01-28T23:10:30.054Z
is_conflict: 0
latitude: 0.00000000
longitude: 0.00000000
altitude: 0.0000
author: 
source_url: 
is_todo: 1
todo_due: 1602760405000
todo_completed: 0
source: joplindev-desktop
source_application: net.cozic.joplindev-desktop
application_data: 
order: 0
user_created_time: 2020-10-15T10:34:16.044Z
user_updated_time: 2020-10-19T17:21:03.394Z
encryption_cipher_text: 
encryption_applied: 0
markup_language: 1
is_shared: 1
share_id: 
conflict_original_id: 
master_key_id: 
user_data: 
deleted_time: 0
is_locked: 0
extracted_resource_ids: 
type_: 1`

const sampleFolderSerialized = `Title

id: 000000000000000000000000000000F1
created_time: 2020-11-11T18:44:14.534Z
updated_time: 2020-11-11T18:44:14.534Z
user_created_time: 2020-11-11T18:44:14.534Z
user_updated_time: 2020-11-11T18:44:14.534Z
encryption_cipher_text: 
encryption_applied: 0
parent_id: 
deleted_time: 0
is_shared: 0
share_id: 
user_data: 
master_key_id: 
icon: 
type_: 2`

func simulateStoreAndSerialize(t *testing.T, serialized string) string {
	t.Helper()
	jop, err := UnserializeJoplinItem(serialized)
	if err != nil {
		t.Fatalf("unserialize: %v", err)
	}
	toSave := map[string]any{}
	for k, v := range jop {
		switch k {
		case "id", "parent_id", "share_id", "type_", "encryption_applied", "updated_time":
			continue
		}
		toSave[k] = v
	}
	content, err := json.Marshal(toSave)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	item := map[string]any{}
	dec := json.NewDecoder(strings.NewReader(string(content)))
	dec.UseNumber()
	if err := dec.Decode(&item); err != nil {
		t.Fatalf("decode: %v", err)
	}
	item["id"] = jop["id"]
	item["parent_id"] = jop["parent_id"]
	item["share_id"] = jop["share_id"]
	item["type_"] = jop["type_"]
	item["encryption_applied"] = jop["encryption_applied"]
	item["updated_time"] = jop["updated_time"]
	return SerializeJoplinItem(item)
}

func TestSerializeRoundtripNote(t *testing.T) {
	got := simulateStoreAndSerialize(t, sampleNoteSerialized)
	if got != sampleNoteSerialized {
		t.Fatalf("roundtrip mismatch:\n--- want ---\n%s\n--- got ---\n%s", sampleNoteSerialized, got)
	}
}

func TestSerializeUnserializeFields(t *testing.T) {
	jop, err := UnserializeJoplinItem(sampleNoteSerialized)
	if err != nil {
		t.Fatal(err)
	}
	if jop["title"] != "Title" {
		t.Errorf("title = %v", jop["title"])
	}
	if jop["body"] != "Body" {
		t.Errorf("body = %v", jop["body"])
	}
	if jop["id"] != "b39dadd7a63742bebf3125fd2a9286d4" {
		t.Errorf("id = %v", jop["id"])
	}
	if jop["latitude"] != "0.00000000" {
		t.Errorf("latitude = %v", jop["latitude"])
	}
	if toInt64(jop["updated_time"]) != 1611875430054 {
		t.Errorf("updated_time = %v (%d)", jop["updated_time"], toInt64(jop["updated_time"]))
	}
	if toInt(jop["type_"]) != 1 {
		t.Errorf("type_ = %v", jop["type_"])
	}
}

func TestLinkedResourceIds(t *testing.T) {
	body := "See [res](:/0123456789abcdef0123456789abcdef) and [ref]: :/ABCDEF0123456789abcdef0123456789\n\n[ref]: :/fedcba0987654321fedcba0987654321\n\n<img src=\":/11111111111111111111111111111111\" /><a href=':/22222222222222222222222222222222'>x</a>"
	ids := LinkedResourceIDs(body)
	want := []string{
		"0123456789abcdef0123456789abcdef",
		"ABCDEF0123456789abcdef0123456789",
		"fedcba0987654321fedcba0987654321",
		"11111111111111111111111111111111",
		"22222222222222222222222222222222",
	}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
}

func TestRevisionRoundTrip(t *testing.T) {
	input := strings.Join([]string{
		"id: 0123456789abcdef0123456789abcdef",
		"parent_id: ",
		"item_id: fedcba0987654321fedcba0987654321",
		"item_type: 1",
		"item_updated_time: 2021-01-28T23:10:30.054Z",
		"title_diff: []",
		"body_diff: []",
		"metadata_diff: {}",
		"encryption_cipher_text: ",
		"encryption_applied: 0",
		"encryption_blob_encrypted: 0",
		"share_id: ",
		"master_key_id: ",
		"created_time: 2021-01-28T23:10:30.054Z",
		"updated_time: 2021-01-28T23:10:30.054Z",
		"user_created_time: 2021-01-28T23:10:30.054Z",
		"user_updated_time: 2021-01-28T23:10:30.054Z",
		"is_locked: 0",
		"type_: 13",
	}, "\n")
	got, err := UnserializeJoplinItem(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"created_time", "updated_time", "user_created_time", "user_updated_time"} {
		if toInt64(got[k]) != 1611875430054 {
			t.Fatalf("%s = %v", k, got[k])
		}
	}
	out := SerializeJoplinItem(got)
	if !strings.Contains(out, "updated_time: 2021-01-28T23:10:30.054Z") || !strings.Contains(out, "created_time: 2021-01-28T23:10:30.054Z") {
		t.Fatalf("serialized revision missing timestamps:\n%s", out)
	}
	again, err := UnserializeJoplinItem(out)
	if err != nil {
		t.Fatal(err)
	}
	if toInt64(again["updated_time"]) != 1611875430054 || toInt(again["type_"]) != 13 {
		t.Fatalf("roundtrip = %v", again)
	}
}
