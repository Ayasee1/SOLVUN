package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"golearn/handler"
	"golearn/model"
	"golearn/repository"
	"golearn/shipping"
)

type experimentShipping struct {
	rates []shipping.Rate
}

func (f *experimentShipping) Rates(shipping.RateRequest) ([]shipping.Rate, error) {
	return f.rates, nil
}

func (f *experimentShipping) CreateShipment(shipping.ShipmentRequest) (*shipping.Shipment, error) {
	return nil, nil
}

func (f *experimentShipping) Tracking(string) (*shipping.Shipment, error) {
	return &shipping.Shipment{Status: "confirmed"}, nil
}

func TestShippingRatesApplyExperimentThreshold(t *testing.T) {
	productRepo := repository.NewMemoryProductRepository()
	policyRepo := repository.NewMemoryShippingSettingsRepository()
	// The base policy must match every cart so the experiment variants can set
	// the threshold; the variant params do the filtering.
	if err := policyRepo.Update(shipping.Policy{
		Enabled: true, Threshold: 1, MaxSubsidy: 15000,
	}); err != nil {
		t.Fatal(err)
	}
	experimentRepo := repository.NewMemoryExperimentRepository()
	if _, err := experimentRepo.Create(model.Experiment{
		Key:    "shipping-threshold",
		Name:   "Shipping threshold",
		Status: "running",
		Variants: []model.ExperimentVariant{
			{Key: "control", Weight: 50, Params: map[string]any{"threshold": float64(5000)}},
			{Key: "treatment", Weight: 50, Params: map[string]any{"threshold": float64(500)}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	shippingHandler := handler.NewShippingHandler(
		&experimentShipping{rates: []shipping.Rate{{
			Courier: "jne", CourierName: "JNE", Service: "reg", ServiceName: "REG", Price: 15000,
		}}},
		productRepo,
	)
	shippingHandler.SetPolicyRepository(policyRepo)
	shippingHandler.SetExperimentRepository(experimentRepo)

	app := fiber.New()
	app.Post("/shipping/rates", shippingHandler.Rates)
	app.Get("/shipping/policy", shippingHandler.GetPolicy)

	treatment := variantSession(t, experimentRepo, "treatment")
	control := variantSession(t, experimentRepo, "control")

	treatmentRates := postRatesForSession(t, app, treatment)
	if treatmentRates.FreeShipping["threshold"].(float64) != 500 {
		t.Errorf("treatment threshold = %v, want 500", treatmentRates.FreeShipping["threshold"])
	}
	if treatmentRates.FreeShipping["eligible"] != true {
		t.Errorf("treatment should be eligible at subtotal 1000")
	}
	if got := treatmentRates.Rates[0]["final_price"].(float64); got != 0 {
		t.Errorf("treatment final price = %v, want 0", got)
	}
	if experiment, ok := treatmentRates.Raw["experiment"].(map[string]any); !ok || experiment["variant"] != "treatment" {
		t.Errorf("experiment echo = %v", treatmentRates.Raw["experiment"])
	}

	controlRates := postRatesForSession(t, app, control)
	if controlRates.FreeShipping["threshold"].(float64) != 5000 {
		t.Errorf("control threshold = %v, want 5000", controlRates.FreeShipping["threshold"])
	}
	if controlRates.FreeShipping["eligible"] != false {
		t.Errorf("control should not be eligible at subtotal 1000")
	}

	// The cart progress bar asks for the policy without quoting rates; it must
	// see the same variant threshold.
	req, _ := http.NewRequest(http.MethodGet, "/shipping/policy?session_id="+treatment, nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	var policy map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&policy); err != nil {
		t.Fatal(err)
	}
	if policy["threshold"].(float64) != 500 {
		t.Errorf("policy threshold = %v, want 500", policy["threshold"])
	}

	// Rates and the policy view are two exposures of the same session, not two
	// exposed sessions.
	report, err := experimentRepo.Report("shipping-threshold", zeroSince())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range report.Variants {
		if row.Key == "treatment" && row.Exposed != 1 {
			t.Errorf("treatment exposed = %d, want 1", row.Exposed)
		}
	}
}

type ratesResponse struct {
	Raw          map[string]any
	Rates        []map[string]any
	FreeShipping map[string]any
}

func postRatesForSession(t *testing.T, app *fiber.App, session string) ratesResponse {
	t.Helper()
	body := `{"destination_postal_code":"40123","session_id":"` + session + `","items":[{"product_id":1,"qty":1}]}`
	req, _ := http.NewRequest(http.MethodPost, "/shipping/rates", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("rates status = %d, want 200", resp.StatusCode)
	}
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	out := ratesResponse{
		Raw:          raw,
		FreeShipping: raw["free_shipping"].(map[string]any),
	}
	for _, item := range raw["rates"].([]any) {
		out.Rates = append(out.Rates, item.(map[string]any))
	}
	return out
}

func zeroSince() time.Time {
	return time.Now().Add(-time.Hour)
}

func variantSession(t *testing.T, repo *repository.MemoryExperimentRepository, want string) string {
	t.Helper()
	for i := 0; i < 200; i++ {
		session := "session-" + string(rune('a'+i%26)) + "-" + string(rune('a'+i/26))
		variant, err := repo.Assign("shipping-threshold", session)
		if err != nil {
			t.Fatal(err)
		}
		if variant == want {
			return session
		}
	}
	t.Fatalf("could not find a %q session", want)
	return ""
}
