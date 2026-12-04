package handler

import (
	"log"

	"golearn/repository"
	"golearn/shipping"
)

// shippingThresholdExperimentKey is the well-known experiment the shipping
// policy reads. Creating an experiment with this key and a variant param
// threshold (and optionally max_subsidy) lets the store run a controlled test
// without a deploy.
const shippingThresholdExperimentKey = "shipping-threshold"

// applyShippingExperiment adjusts the policy for the session's assigned
// variant and records an exposure, because the adjusted threshold is what the
// visitor actually sees. Exposure is idempotent per session so the cart and the
// checkout quote do not count twice.
//
// A missing, stopped, or malformed experiment leaves the base policy intact;
// shipping must keep working even when the experiment service is empty.
func applyShippingExperiment(repo repository.ExperimentRepository, sessionID string, policy shipping.Policy) (shipping.Policy, string) {
	if repo == nil || sessionID == "" {
		return policy, ""
	}
	experiment, err := repo.Get(shippingThresholdExperimentKey)
	if err != nil || experiment.Status != "running" {
		return policy, ""
	}
	variant, err := repo.Assign(shippingThresholdExperimentKey, sessionID)
	if err != nil || variant == "" {
		return policy, ""
	}

	for _, arm := range experiment.Variants {
		if arm.Key != variant {
			continue
		}
		if enabled, ok := boolParam(arm.Params["enabled"]); ok {
			policy.Enabled = enabled
		}
		if threshold, ok := intParam(arm.Params["threshold"]); ok && threshold >= 0 {
			policy.Threshold = threshold
		}
		if subsidy, ok := intParam(arm.Params["max_subsidy"]); ok && subsidy >= 0 {
			policy.MaxSubsidy = subsidy
		}
		break
	}

	// Every assigned variant is an exposure, even a control arm with no
	// overrides: otherwise control would report zero and SRM would always fire.
	if err := repo.MarkExposed(shippingThresholdExperimentKey, sessionID, variant,
		shippingThresholdExperimentKey+":"+sessionID); err != nil {
		log.Printf("failed to record shipping experiment exposure: %v", err)
	}
	return policy, variant
}

func intParam(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	case float32:
		return int(typed), true
	}
	return 0, false
}

func boolParam(value any) (bool, bool) {
	typed, ok := value.(bool)
	return typed, ok
}
