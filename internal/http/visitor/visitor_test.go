package visitor

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

func TestID(t *testing.T) {
	t.Parallel()
	valid := uuid.New()
	cases := []struct {
		name   string
		header string
		want   uuid.UUID
		ok     bool
	}{
		{"valid", valid.String(), valid, true},
		{"spaces trimmed", "  " + valid.String() + " ", valid, true},
		{"missing", "", uuid.Nil, false},
		{"nil uuid", uuid.Nil.String(), uuid.Nil, false},
		{"garbage", "not-a-uuid-not-a-uuid-not-a-uuid-xx", uuid.Nil, false},
		{"braces form", "{" + valid.String() + "}", uuid.Nil, false},
		{"urn form", "urn:uuid:" + valid.String(), uuid.Nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodPut, "/", nil)
			if tc.header != "" {
				req.Header.Set(Header, tc.header)
			}
			c := echo.New().NewContext(req, httptest.NewRecorder())
			got, err := ID(c)
			if (err == nil) != tc.ok || got != tc.want {
				t.Fatalf("ID() = %v, %v; want %v, ok=%v", got, err, tc.want, tc.ok)
			}
		})
	}
}
