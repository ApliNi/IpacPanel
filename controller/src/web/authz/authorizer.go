package authz

import (
	cfg "IpacPanel/controller/src/config"
	"strings"

	process "IpacPanel/controller/src/process"
)

type authorizer struct{}

func (a *authorizer) CanAccessInstance(principal *Principal, instanceName string) bool {
	return a.canAccessInstance(principal, instanceName, false)
}

func (a *authorizer) CanAccessInstanceExact(principal *Principal, instanceName string) bool {
	return a.canAccessInstance(principal, instanceName, true)
}

func (a *authorizer) canAccessInstance(principal *Principal, instanceName string, exact bool) bool {
	if !exact {
		instanceName = strings.TrimSpace(instanceName)
	}
	if principal == nil || principal.Role == UserRoleNone {
		return false
	}
	if principal.Role == UserRoleAdmin {
		return true
	}
	if principal.Role != UserRoleInstance || instanceName == "" {
		return false
	}
	for _, allowed := range principal.AllowInstances {
		if strings.TrimSpace(allowed) == instanceName {
			return true
		}
	}
	sp, ok := process.Get(instanceName)
	if !ok || sp == nil {
		return false
	}
	group := strings.TrimSpace(sp.InstanceSnapshot().Group)
	if group == "" {
		group = cfg.UngroupedGroupLabel
	}
	for _, allowed := range principal.AllowGroups {
		if strings.TrimSpace(allowed) == group {
			return true
		}
	}
	return false
}

func (a *authorizer) RequireInstanceProcess(principal *Principal, name string) (*process.InstanceProcess, error) {
	return a.requireInstanceProcess(principal, name, false)
}

func (a *authorizer) RequireInstanceProcessExact(principal *Principal, name string) (*process.InstanceProcess, error) {
	return a.requireInstanceProcess(principal, name, true)
}

func (a *authorizer) requireInstanceProcess(principal *Principal, name string, exact bool) (*process.InstanceProcess, error) {
	if !exact {
		name = strings.TrimSpace(name)
	}
	if name == "" {
		return nil, ErrInstanceRequired
	}
	if !a.canAccessInstance(principal, name, exact) {
		return nil, ErrInstanceNotFound
	}
	sp, ok := process.Get(name)
	if !ok || sp == nil || sp.IsDeleting() {
		return nil, ErrInstanceNotFound
	}
	return sp, nil
}

func (a *authorizer) RequireAccessibleInstanceName(principal *Principal, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrInstanceRequired
	}
	if !a.CanAccessInstance(principal, name) {
		return "", ErrInstanceNotFound
	}
	return name, nil
}
