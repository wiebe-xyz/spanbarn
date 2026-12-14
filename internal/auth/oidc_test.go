package auth

import "testing"

func TestOIDCClientAllowed(t *testing.T) {
	cli := NewOIDCClient(OIDCConfig{
		Issuer:                  "https://iam.example.com",
		ClientID:                "spanbarn",
		ClientSecret:            "sek",
		RedirectURL:             "https://spanbarn.example.com/api/v1/oidc/callback",
		RequiredOrganizationIDs: []string{"org_home"},
	})

	cases := []struct {
		name   string
		claims OIDCClaims
		want   bool
	}{
		{"owner", OIDCClaims{OrganizationID: "org_home", Roles: []string{"owner"}}, true},
		{"organization_admin", OIDCClaims{OrganizationID: "org_home", Roles: []string{"organization_admin"}}, true},
		{"operator", OIDCClaims{OrganizationID: "org_home", Roles: []string{"operator"}}, true},
		{"owner of another organization", OIDCClaims{OrganizationID: "org_other", Roles: []string{"owner"}}, false},
		{"owner with no organization", OIDCClaims{Roles: []string{"owner"}}, false},
		{"group member", OIDCClaims{OrganizationID: "org_home", Groups: []string{"spanbarn-users"}}, false},
		{"no claims", OIDCClaims{}, false},
		{"unrelated role", OIDCClaims{OrganizationID: "org_home", Roles: []string{"member"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cli.Allowed(tc.claims); got != tc.want {
				t.Errorf("Allowed(%+v) = %v, want %v", tc.claims, got, tc.want)
			}
		})
	}
}

func TestOIDCConfigEnabled(t *testing.T) {
	cases := []struct {
		name string
		cfg  OIDCConfig
		want bool
	}{
		{"all set", OIDCConfig{Issuer: "i", ClientID: "c", ClientSecret: "s", RedirectURL: "r"}, true},
		{"missing issuer", OIDCConfig{ClientID: "c", ClientSecret: "s", RedirectURL: "r"}, false},
		{"missing client_id", OIDCConfig{Issuer: "i", ClientSecret: "s", RedirectURL: "r"}, false},
		{"missing secret", OIDCConfig{Issuer: "i", ClientID: "c", RedirectURL: "r"}, false},
		{"missing redirect", OIDCConfig{Issuer: "i", ClientID: "c", ClientSecret: "s"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.Enabled(); got != tc.want {
				t.Errorf("Enabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestOIDCClaimsPreferredName(t *testing.T) {
	cases := []struct {
		claims OIDCClaims
		want   string
	}{
		{OIDCClaims{PreferredUsername: "alice", Email: "a@x"}, "alice"},
		{OIDCClaims{Email: "a@x"}, "a@x"},
		{OIDCClaims{Name: "Alice"}, "Alice"},
		{OIDCClaims{Subject: "sub-1"}, "sub-1"},
		{OIDCClaims{}, ""},
	}
	for _, tc := range cases {
		if got := tc.claims.PreferredName(); got != tc.want {
			t.Errorf("PreferredName(%+v) = %q, want %q", tc.claims, got, tc.want)
		}
	}
}

// An instance with no organization configured refuses every token, whichever
// organization and role it names.
func TestOIDCClientAllowedRefusesWhenOrganizationUnset(t *testing.T) {
	cli := NewOIDCClient(OIDCConfig{Issuer: "i", ClientID: "c", ClientSecret: "s", RedirectURL: "r"})
	for _, claims := range []OIDCClaims{
		{OrganizationID: "org_home", Roles: []string{"owner"}},
		{Roles: []string{"owner"}},
	} {
		if cli.Allowed(claims) {
			t.Errorf("Allowed(%+v) = true with no organization configured", claims)
		}
	}
}

func TestOIDCClientAllowedOrganizationList(t *testing.T) {
	c := NewOIDCClient(OIDCConfig{RequiredOrganizationIDs: []string{"org_home", "org_e2e"}})
	cases := []struct {
		name   string
		claims OIDCClaims
		want   bool
	}{
		{"first organization", OIDCClaims{OrganizationID: "org_home", Roles: []string{"owner"}}, true},
		{"listed second organization", OIDCClaims{OrganizationID: "org_e2e", Roles: []string{"operator"}}, true},
		{"organization outside the list", OIDCClaims{OrganizationID: "org_new", Roles: []string{"owner"}}, false},
		{"prefix of a listed id", OIDCClaims{OrganizationID: "org_hom", Roles: []string{"owner"}}, false},
		{"no organization claim", OIDCClaims{Roles: []string{"owner"}}, false},
		{"listed organization without a role", OIDCClaims{OrganizationID: "org_e2e", Roles: []string{"member"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.Allowed(tc.claims); got != tc.want {
				t.Fatalf("Allowed = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestOwnerOrganizationIsTheFirstListed(t *testing.T) {
	c := NewOIDCClient(OIDCConfig{RequiredOrganizationIDs: []string{"org_home", "org_e2e"}})
	if got := c.OwnerOrganization(); got != "org_home" {
		t.Fatalf("OwnerOrganization = %q, want org_home", got)
	}
	if got := NewOIDCClient(OIDCConfig{}).OwnerOrganization(); got != "" {
		t.Fatalf("OwnerOrganization with no list = %q, want empty", got)
	}
}
