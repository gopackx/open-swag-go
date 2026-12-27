package examples

import (
	"reflect"
	"testing"
	"time"
)

// money hides its representation behind MarshalJSON, like decimal.Decimal.
type money struct{ cents int }

func (m money) MarshalJSON() ([]byte, error) { return []byte("1.5"), nil }

// textID is written as a JSON string, like uuid.UUID.
type textID [16]byte

func (textID) MarshalText() ([]byte, error) { return []byte("x"), nil }

func TestGeneratorHeuristicsMatchWordsAndTypes(t *testing.T) {
	type address struct {
		City string `json:"city"`
	}
	type sample struct {
		Message       string      `json:"message"`
		Pages         int         `json:"pages"`
		Discount      float64     `json:"discount"`
		Country       string      `json:"country"`
		Paid          bool        `json:"paid"`
		EmailVerified bool        `json:"email_verified"`
		StatusCode    int         `json:"statusCode"`
		AgeText       string      `json:"age"`
		Address       address     `json:"address"`
		Tokens        []string    `json:"token"`
		Date          time.Time   `json:"date"`
		UserAge       int         `json:"userAge"`
		OwnerID       int64       `json:"ownerID"`
		ParentID      *string     `json:"parentId"`
		HomepageURL   string      `json:"homepageURL"`
		Address2      *string     `json:"address2"`
		Username      string      `json:"username"`
		EmailCount    int         `json:"email_count"`
		Price         money       `json:"price"`
		TextID        textID      `json:"text_id"`
		Status        interface{} `json:"status"`
	}
	want := map[string]interface{}{
		"message":        "string",
		"pages":          42,
		"discount":       3.14,
		"country":        "string",
		"paid":           true,
		"email_verified": true,
		"statusCode":     42,
		"age":            "string",
		"address":        map[string]interface{}{"city": "string"},
		"token":          []interface{}{"string"},
		"date":           "2024-01-15T10:30:00Z",
		"userAge":        25,
		"ownerID":        1,
		"parentId":       "550e8400-e29b-41d4-a716-446655440000",
		"homepageURL":    "https://example.com",
		"address2":       "123 Main St, City, Country",
		"username":       "John Doe",
		"email_count":    100,
		"price":          99.99,
		"text_id":        "550e8400-e29b-41d4-a716-446655440000",
		"status":         "active",
	}
	got := New(Config{}).GenerateJSON(sample{})
	for name, w := range want {
		if !reflect.DeepEqual(got[name], w) {
			t.Errorf("%s = %#v, want %#v", name, got[name], w)
		}
	}
}
