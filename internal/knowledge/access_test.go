package knowledge

import (
	"errors"
	"testing"
)

func TestAccessPolicyValidate(t *testing.T) {
	tests := []struct {
		name    string
		policy  AccessPolicy
		wantErr bool
	}{
		{name: "internal", policy: AccessPolicy{Audience: AudienceInternal}},
		{name: "public", policy: AccessPolicy{Audience: AudiencePublic}},
		{name: "internal with explicitly granted private", policy: AccessPolicy{Audience: AudienceInternal, IncludePrivate: true}},
		{name: "unsupported audience", policy: AccessPolicy{Audience: "editor"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.policy.validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("validate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("validate() error = %v, want ErrInvalidRequest", err)
			}
		})
	}
}

func TestNormalizeSearchRequest(t *testing.T) {
	tests := []struct {
		name       string
		req        SearchRequest
		wantQuery  string
		wantLimit  int
		wantOffset int
		wantErr    bool
	}{
		{name: "defaults and trims query", req: SearchRequest{Query: "  тема  "}, wantQuery: "тема", wantLimit: 50},
		{name: "keeps explicit pagination", req: SearchRequest{Query: "x", Limit: 25, Offset: 40}, wantQuery: "x", wantLimit: 25, wantOffset: 40},
		{name: "zero limit uses default", req: SearchRequest{Query: "x", Limit: 0}, wantQuery: "x", wantLimit: 50},
		{name: "negative limit uses default", req: SearchRequest{Query: "x", Limit: -1}, wantQuery: "x", wantLimit: 50},
		{name: "empty query", req: SearchRequest{Query: "  "}, wantErr: true},
		{name: "limit too high", req: SearchRequest{Query: "x", Limit: 101}, wantErr: true},
		{name: "negative offset", req: SearchRequest{Query: "x", Offset: -1}, wantErr: true},
		{name: "offset too high", req: SearchRequest{Query: "x", Offset: 1000001}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, limit, offset, err := normalizeSearchRequest(tt.req)
			if (err != nil) != tt.wantErr {
				t.Fatalf("normalizeSearchRequest() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("error = %v, want ErrInvalidRequest", err)
				}
				return
			}
			if q != tt.wantQuery || limit != tt.wantLimit || offset != tt.wantOffset {
				t.Fatalf("got (%q, %d, %d), want (%q, %d, %d)", q, limit, offset, tt.wantQuery, tt.wantLimit, tt.wantOffset)
			}
		})
	}
}
