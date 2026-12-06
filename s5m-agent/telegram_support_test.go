package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateSupportLink(t *testing.T) {
	cases := []struct {
		name string
		link supportLink
		want bool
	}{
		{name: "telegram", link: supportLink{ID: "tg", Type: "telegram", Title: "Telegram 客服", URL: "https://t.me/example", Enabled: true}, want: true},
		{name: "whatsapp", link: supportLink{ID: "wa", Type: "whatsapp", Title: "WhatsApp", URL: "https://wa.me/85512345678", Enabled: true}, want: true},
		{name: "documentation", link: supportLink{ID: "docs", Type: "docs", Title: "使用帮助", URL: "https://docs.example.com/guide", Enabled: true}, want: true},
		{name: "website", link: supportLink{ID: "web", Type: "website", Title: "官网", URL: "https://example.com", Enabled: true}, want: true},
		{name: "reject http", link: supportLink{ID: "tg", Type: "telegram", Title: "客服", URL: "http://t.me/example", Enabled: true}},
		{name: "reject fake telegram domain", link: supportLink{ID: "tg", Type: "telegram", Title: "客服", URL: "https://t.me.example.org/example", Enabled: true}},
		{name: "reject wrong whatsapp domain", link: supportLink{ID: "wa", Type: "whatsapp", Title: "客服", URL: "https://example.com/wa", Enabled: true}},
		{name: "reject credentials", link: supportLink{ID: "web", Type: "website", Title: "官网", URL: "https://user@example.com", Enabled: true}},
		{name: "reject unknown type", link: supportLink{ID: "x", Type: "custom", Title: "链接", URL: "https://example.com", Enabled: true}},
		{name: "reject empty path", link: supportLink{ID: "tg", Type: "telegram", Title: "客服", URL: "https://t.me", Enabled: true}},
		{name: "reject newline", link: supportLink{ID: "web", Type: "website", Title: "官网", URL: "https://example.com/\n", Enabled: true}},
		{name: "reject invalid id", link: supportLink{ID: "bad id", Type: "website", Title: "官网", URL: "https://example.com", Enabled: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, got := validateSupportLink(tc.link)
			if got != tc.want {
				t.Fatalf("valid = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestConfiguredSupportLinks(t *testing.T) {
	t.Setenv("S5M_SUPPORT_LINKS", `[
		{"id":"tg","type":"telegram","title":"Telegram 客服","description":"技术支持","url":"https://t.me/example","enabled":true},
		{"id":"wa","type":"whatsapp","title":"WhatsApp","url":"https://wa.me/85512345678","enabled":true},
		{"id":"docs","type":"docs","title":"帮助文档","url":"https://docs.example.com","enabled":false},
		{"id":"bad","type":"telegram","title":"伪造入口","url":"https://example.com","enabled":true},
		{"id":"tg","type":"telegram","title":"重复 ID","url":"https://t.me/another","enabled":true}
	]`)
	links := configuredSupportLinks()
	if len(links) != 2 || links[0].ID != "tg" || links[1].ID != "wa" {
		t.Fatalf("unexpected configured links: %#v", links)
	}
	t.Setenv("S5M_SUPPORT_LINKS", "{invalid")
	if got := configuredSupportLinks(); len(got) != 0 {
		t.Fatalf("malformed config should fail closed: %#v", got)
	}
}

func TestConfiguredSupportLinksEnforcesLimits(t *testing.T) {
	for _, count := range []int{12, 13} {
		links := make([]supportLink, count)
		for i := range links {
			links[i] = supportLink{ID: fmt.Sprintf("link-%d", i), Type: "website", Title: "Help", URL: "https://example.com/help", Enabled: true}
		}
		raw, err := json.Marshal(links)
		if err != nil { t.Fatal(err) }
		t.Setenv("S5M_SUPPORT_LINKS", string(raw))
		got := configuredSupportLinks()
		want := count
		if count == 13 { want = 0 }
		if len(got) != want { t.Fatalf("count %d: got %d links, want %d", count, len(got), want) }
	}
	t.Setenv("S5M_SUPPORT_LINKS", strings.Repeat("x", (32<<10)+1))
	if got := configuredSupportLinks(); len(got) != 0 {
		t.Fatalf("oversized configuration returned links: %#v", got)
	}
}

func TestSupportLinksHandler(t *testing.T) {
	t.Setenv("S5M_SUPPORT_LINKS", `[{"id":"tg","type":"telegram","title":"Telegram","url":"https://t.me/example","enabled":true}]`)
	req := httptest.NewRequest(http.MethodGet, "/api/support-links", nil)
	rec := httptest.NewRecorder()
	supportLinksHandler(rec, req)
	if rec.Code != http.StatusOK { t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK) }
	var payload struct { Links []supportLink `json:"links"` }
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil { t.Fatalf("decode response: %v", err) }
	if len(payload.Links) != 1 || payload.Links[0].URL != "https://t.me/example" { t.Fatalf("unexpected payload: %#v", payload) }
	if rec.Header().Get("Cache-Control") != "no-store" { t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control")) }
	req = httptest.NewRequest(http.MethodPost, "/api/support-links", nil)
	rec = httptest.NewRecorder()
	supportLinksHandler(rec, req)
	if rec.Code != http.StatusMethodNotAllowed { t.Fatalf("POST status = %d, want %d", rec.Code, http.StatusMethodNotAllowed) }
}
