package shipping

import (
	"sort"
	"strings"
	"time"
)

// PolicyConditions decide whether a policy version applies to a cart. Zero
// values mean "no bound": an empty min subtotal applies to any cart, an empty
// zone list applies everywhere. Categories and customer segments are reserved
// for a later version; they are not evaluated yet.
type PolicyConditions struct {
	MinSubtotal   int      `json:"min_subtotal"`
	MaxSubtotal   int      `json:"max_subtotal"`
	MaxWeightGram int      `json:"max_weight_gram"`
	ZonePrefixes  []string `json:"zone_prefixes"`
}

// PolicyActions are what a matching policy does. CheapestOnly is reserved: the
// engine always subsidises the cheapest eligible courier.
type PolicyActions struct {
	FreeShipping bool `json:"free_shipping"`
	MaxSubsidy   int  `json:"max_subsidy"`
	CheapestOnly bool `json:"cheapest_only"`
}

// PolicyVersion is an immutable row in the policy history. Changes create a new
// version; activation, deactivation, and rollback are audited.
type PolicyVersion struct {
	ID         int64            `json:"id"`
	Name       string           `json:"name"`
	Version    int              `json:"version"`
	Priority   int              `json:"priority"`
	Conditions PolicyConditions `json:"conditions"`
	Actions    PolicyActions    `json:"actions"`
	StartsAt   *time.Time       `json:"starts_at,omitempty"`
	EndsAt     *time.Time       `json:"ends_at,omitempty"`
	Active     bool             `json:"active"`
	CreatedBy  string           `json:"created_by"`
	ApprovedBy string           `json:"approved_by"`
	CreatedAt  time.Time        `json:"created_at"`
}

// PolicyAudit is one append-only entry in the policy history.
type PolicyAudit struct {
	ID        int64          `json:"id"`
	PolicyID  int64          `json:"policy_id"`
	Action    string         `json:"action"`
	Actor     string         `json:"actor"`
	Snapshot  *PolicyVersion `json:"snapshot,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// EnabledAt reports whether the version is inside its scheduling window.
func (v PolicyVersion) EnabledAt(now time.Time) bool {
	if v.StartsAt != nil && now.Before(*v.StartsAt) {
		return false
	}
	if v.EndsAt != nil && !now.Before(*v.EndsAt) {
		return false
	}
	return true
}

// Applies reports whether the cart matches this version. A version with
// FreeShipping=false is still considered a match: it acts as a blocking rule so
// a higher-priority kill switch can stop lower rules from applying.
func (v PolicyVersion) Applies(subtotal, weight int, postalCode string, now time.Time) bool {
	if !v.EnabledAt(now) {
		return false
	}
	if v.Conditions.MinSubtotal > 0 && subtotal < v.Conditions.MinSubtotal {
		return false
	}
	if v.Conditions.MaxSubtotal > 0 && subtotal > v.Conditions.MaxSubtotal {
		return false
	}
	if v.Conditions.MaxWeightGram > 0 && weight > v.Conditions.MaxWeightGram {
		return false
	}
	if len(v.Conditions.ZonePrefixes) == 0 {
		return true
	}
	for _, prefix := range v.Conditions.ZonePrefixes {
		prefix = strings.TrimSpace(prefix)
		if prefix != "" && strings.HasPrefix(postalCode, prefix) {
			return true
		}
	}
	return false
}

// Policy converts the version to the runtime policy used by ApplyPolicy.
// Threshold is at least 1 so an enabled policy with no minimum still applies to
// any non-empty cart.
func (v PolicyVersion) Policy() Policy {
	threshold := v.Conditions.MinSubtotal
	if threshold <= 0 {
		threshold = 1
	}
	return Policy{
		Enabled:       v.Actions.FreeShipping,
		Threshold:     threshold,
		MaxSubsidy:    v.Actions.MaxSubsidy,
		ZonePrefixes:  append([]string(nil), v.Conditions.ZonePrefixes...),
		MaxWeightGram: v.Conditions.MaxWeightGram,
	}
}

// Resolve returns the first matching version in priority order. A matching
// disabled version blocks lower priorities, which is what makes the kill switch
// deterministic. The returned policy may be disabled.
func Resolve(versions []PolicyVersion, subtotal, weight int, postalCode string, now time.Time) (PolicyVersion, bool) {
	ordered := make([]PolicyVersion, len(versions))
	copy(ordered, versions)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Priority != ordered[j].Priority {
			return ordered[i].Priority > ordered[j].Priority
		}
		if ordered[i].Version != ordered[j].Version {
			return ordered[i].Version > ordered[j].Version
		}
		return ordered[i].ID > ordered[j].ID
	})
	for _, version := range ordered {
		if version.Applies(subtotal, weight, postalCode, now) {
			return version, true
		}
	}
	return PolicyVersion{}, false
}
