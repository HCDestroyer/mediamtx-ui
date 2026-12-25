package auth

import "testing"

func TestAllows(t *testing.T) {
	for _, c := range []struct {
		role, need string
		want       bool
	}{
		{RoleTech, "", true},
		{RoleTech, RoleTech, true},
		{RoleTech, RoleSupport, false}, // billing and subscribers' data: the front desk's
		{RoleTech, RoleOperator, false},
		{RoleSupport, RoleTech, true},
		{RoleSupport, RoleSupport, true},
		{RoleOperator, RoleTech, true},
		{RoleOperator, RoleSupport, true},
		{RoleAdmin, RoleAdmin, true},
		{RoleViewer, RoleTech, false},
		{RoleViewer, "", true},
		{"root", "", false},
	} {
		if got := Allows(c.role, c.need); got != c.want {
			t.Errorf("Allows(%q, %q) = %v, want %v", c.role, c.need, got, c.want)
		}
	}
	if !ValidRole(RoleTech) {
		t.Error("tech is a role that can be assigned")
	}
}

func TestACustomRoleOpensOnlyItsAreas(t *testing.T) {
	r := CustomRole{Areas: map[string]string{"subscribers": AccessRead, "lineup": AccessWrite}}
	for _, c := range []struct {
		method, path string
		want         bool
	}{
		{"GET", "/api/v1/iptv/subscribers/7", true},
		{"PUT", "/api/v1/iptv/subscribers/7", false},
		{"GET", "/api/v1/iptv/subscribers/7/lists", false}, // the links play the line: not for who only looks
		{"GET", "/api/v1/iptv/subscribers/7/lists/file", false},
		{"PUT", "/api/v1/iptv/radios", true},
		{"GET", "/api/v1/iptv/blocks", false},
	} {
		if got := CustomAllows(r, RoleSupport, c.method, c.path); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.method, c.path, got, c.want)
		}
	}
	r.Areas["subscribers"] = AccessWrite
	if !CustomAllows(r, RoleSupport, "GET", "/api/v1/iptv/subscribers/7/lists") {
		t.Error("who manages the lines hands out their links")
	}
}
