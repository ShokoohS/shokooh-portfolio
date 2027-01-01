package domain

import "slices"

type Permission string

const (
	PermissionContentRead    Permission = "content:read"
	PermissionContentWrite   Permission = "content:write"
	PermissionContentPublish Permission = "content:publish"
	PermissionMediaWrite     Permission = "media:write"
	PermissionMessagesRead   Permission = "messages:read"
	PermissionMessagesWrite  Permission = "messages:write"
	PermissionSettingsWrite  Permission = "settings:write"
	PermissionAnalyticsRead  Permission = "analytics:read"
	PermissionAuditRead      Permission = "audit:read"
	PermissionUsersManage    Permission = "users:manage"
)

type Role string

const RoleOwner Role = "owner"

var rolePermissions = map[Role][]Permission{
	RoleOwner: {
		PermissionContentRead,
		PermissionContentWrite,
		PermissionContentPublish,
		PermissionMediaWrite,
		PermissionMessagesRead,
		PermissionMessagesWrite,
		PermissionSettingsWrite,
		PermissionAnalyticsRead,
		PermissionAuditRead,
		PermissionUsersManage,
	},
}

func ParseRole(raw string) (Role, error) {
	role := Role(raw)
	if _, known := rolePermissions[role]; !known {
		return "", ValidationError{Field: "role", Code: "unknown", Message: "the role is not recognised"}
	}
	return role, nil
}

func (r Role) Permissions() []Permission {
	return slices.Clone(rolePermissions[r])
}

func (r Role) Grants(permission Permission) bool {
	return slices.Contains(rolePermissions[r], permission)
}

func (r Role) String() string { return string(r) }
