package server

import (
	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/permissions"
)

// jobPermissionsMessage is a job's permissions and, when it calls a
// workflow, what that workflow asks for beyond them.
func jobPermissionsMessage(own permissions.Effective, called *permissions.Called) *corev1.JobPermissions {
	out := &corev1.JobPermissions{Source: permissionsSource(own.Source), All: own.All, Scopes: scopeMessages(own.Scopes)}
	if called == nil {
		return out
	}
	out.Called = &corev1.CalledPermissions{State: calledState(called.State), Asked: scopeMessages(called.Asked)}
	for _, m := range called.Missing {
		out.Called.Missing = append(out.Called.Missing, &corev1.MissingPermission{Scope: m.Scope, Asked: levelMessage(m.Asked), Given: levelMessage(m.Given)})
	}
	return out
}

func scopeMessages(scopes map[string]permissions.Level) []*corev1.PermissionScope {
	var out []*corev1.PermissionScope
	for _, scope := range permissions.SortedScopes(scopes) {
		out = append(out, &corev1.PermissionScope{Scope: scope, Level: levelMessage(scopes[scope])})
	}
	return out
}

func levelMessage(level permissions.Level) corev1.PermissionLevel {
	switch level {
	case permissions.Read:
		return corev1.PermissionLevel_PERMISSION_LEVEL_READ
	case permissions.Write:
		return corev1.PermissionLevel_PERMISSION_LEVEL_WRITE
	default:
		return corev1.PermissionLevel_PERMISSION_LEVEL_NONE
	}
}

func permissionsSource(source permissions.Source) corev1.PermissionsSource {
	switch source {
	case permissions.SourceJob:
		return corev1.PermissionsSource_PERMISSIONS_SOURCE_JOB
	case permissions.SourceWorkflow:
		return corev1.PermissionsSource_PERMISSIONS_SOURCE_WORKFLOW
	case permissions.SourceUnknown:
		return corev1.PermissionsSource_PERMISSIONS_SOURCE_UNKNOWN
	default:
		return corev1.PermissionsSource_PERMISSIONS_SOURCE_REPOSITORY_DEFAULT
	}
}

func calledState(state permissions.CalledState) corev1.CalledPermissionsState {
	switch state {
	case permissions.CalledRead:
		return corev1.CalledPermissionsState_CALLED_PERMISSIONS_STATE_READ
	case permissions.CalledRemote:
		return corev1.CalledPermissionsState_CALLED_PERMISSIONS_STATE_REMOTE
	case permissions.CalledUnreadable:
		return corev1.CalledPermissionsState_CALLED_PERMISSIONS_STATE_UNREADABLE
	default:
		return corev1.CalledPermissionsState_CALLED_PERMISSIONS_STATE_CALLER_UNKNOWN
	}
}
