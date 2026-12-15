package nnas

import (
	"encoding/xml"
	"net/http/httptest"
	"reflect"
	"testing"

	"openpak/nn-account/internal/store"
)

func TestMappedIDs(t *testing.T) {
	matches := []store.PNIDName{{PID: 1234567890, Username: "TestUser"}}
	for _, tc := range []struct {
		from, to string
		inputs   []string
		want     []mapping
	}{
		{"pid", "user_id", []string{"0", "1234567890", "bad"}, []mapping{{"0", ""}, {"1234567890", "TestUser"}, {"bad", ""}}},
		{"user_id", "pid", []string{"testuser", "missing", "testuser"}, []mapping{{"testuser", "1234567890"}, {"missing", ""}, {"testuser", "1234567890"}}},
	} {
		got := mappedIDs(tc.from, tc.to, tc.inputs, matches)
		if !reflect.DeepEqual(got.Items, tc.want) {
			t.Errorf("%s to %s: %+v", tc.from, tc.to, got)
		}
	}
}

func TestMappedIDsInvalidInput(t *testing.T) {
	s := New(nil, nil, nil)
	for _, tc := range []struct {
		query  string
		status int
	}{
		{"input_type=pid&output_type=user_id", 400},
		{"input_type=pid&output_type=user_id&input=bad%26id", 200},
	} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/api/admin/mapped_ids?"+tc.query, nil))
		if rec.Code != tc.status {
			t.Fatalf("status %d", rec.Code)
		}
		if tc.status == 200 {
			var result mappingList
			if err := xml.Unmarshal(rec.Body.Bytes(), &result); err != nil || len(result.Items) != 1 || result.Items[0] != (mapping{"bad&id", ""}) || rec.Header().Get("X-Nintendo-Date") == "" {
				t.Fatalf("invalid response: %s", rec.Body)
			}
		}
	}
}
