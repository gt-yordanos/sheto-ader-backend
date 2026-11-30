package identity

import "testing"

func TestRolePermissions(t *testing.T) {
	cases := []struct {
		role       string
		permission string
		want       bool
	}{
		{"owner", PermissionMembershipWrite, true},
		{"manager", PermissionMembershipWrite, true},
		{"cashier", PermissionMembershipWrite, false},
		{"cashier", PermissionDeviceRead, true},
		{"cashier", PermissionDeviceDelete, true},
	}

	for _, testCase := range cases {
		principal := Principal{Role: testCase.role}
		if got := principal.Can(testCase.permission); got != testCase.want {
			t.Fatalf("role %s permission %s = %t, want %t", testCase.role, testCase.permission, got, testCase.want)
		}
	}
}
