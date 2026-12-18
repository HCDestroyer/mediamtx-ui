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
