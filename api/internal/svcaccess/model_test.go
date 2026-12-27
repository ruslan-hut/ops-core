package svcaccess

import "testing"

func TestValidClientID(t *testing.T) {
	tests := []struct {
		id   string
		want bool
	}{
		{"warehouse-app", true},
		{"bank-gateway", true},
		{"ab", false},
		{"Cherry", false},
		{"9pick", false},
		{"pick_tsd", false},
		// The shape of a dynamically registered MCP client's id.
		{"0123456789abcdef0123456789abcdef", false},
		{"a123456789abcdef0123456789abcdef", false},
	}
	for _, tt := range tests {
		if got := validClientID(tt.id); got != tt.want {
			t.Errorf("validClientID(%q) = %v, want %v", tt.id, got, tt.want)
		}
	}
}

func TestValidRedirect(t *testing.T) {
	tests := []struct {
		uri  string
		want bool
	}{
		{"https://pick.example.com/auth/callback", true},
		{"http://localhost:5173/cb", true},
		{"http://127.0.0.1/cb", true},
		{"http://pick.example.com/cb", false},
		{"https://pick.example.com/cb#x", false},
		{"https://user@pick.example.com/cb", false},
		{"pick.example.com/cb", false},
		{"javascript:alert(1)", false},
	}
	for _, tt := range tests {
		if got := validRedirect(tt.uri); got != tt.want {
			t.Errorf("validRedirect(%q) = %v, want %v", tt.uri, got, tt.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	role := []Role{{Code: "manager", NameEN: "Manager", NameUK: "Менеджер"}}
	uris := []string{"https://a.example.com/cb"}
	tests := []struct {
		name  string
		sname string
		uris  []string
		roles []Role
		code  string
	}{
		{"ok", " Warehouse App ", uris, role, ""},
		{"no name", " ", uris, role, "invalid_name"},
		{"no redirect", "X", nil, role, "invalid_redirect_uri"},
		{"bad redirect", "X", []string{"http://a.example.com/cb"}, role, "invalid_redirect_uri"},
		{"no roles", "X", uris, nil, "invalid_roles"},
		{"bad code", "X", uris, []Role{{Code: "Team Lead", NameEN: "a", NameUK: "b"}}, "invalid_roles"},
		{"one language", "X", uris, []Role{{Code: "a", NameEN: "a"}}, "invalid_roles"},
		{"repeated", "X", uris, append(role, role[0]), "invalid_roles"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, _, _, fe := normalize(tt.sname, tt.uris, tt.roles)
			got := ""
			if fe != nil {
				got = fe.code
			}
			if got != tt.code {
				t.Fatalf("code = %q, want %q", got, tt.code)
			}
			if fe == nil && name != "Warehouse App" {
				t.Errorf("name = %q", name)
			}
		})
	}
}

func TestCheckSecret(t *testing.T) {
	secret, hash, err := newSecret()
	if err != nil {
		t.Fatal(err)
	}
	s := Service{SecretHash: hash}
	if !s.CheckSecret(secret) || s.CheckSecret(secret+"x") || s.CheckSecret("") {
		t.Error("CheckSecret")
	}
	if (Service{}).CheckSecret("") {
		t.Error("an empty hash accepts an empty secret")
	}
}
