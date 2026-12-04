package repository

import (
	"testing"

	"golearn/model"
)

func TestMemoryPaymentFeeRules(t *testing.T) {
	repo := NewMemoryPaymentFeeRepository()
	rules := model.PaymentFeeRules{Methods: map[string]model.FeeRule{
		"qris": {PercentBPS: 70, Flat: 500},
	}}
	if err := repo.Update(rules); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get()
	if err != nil {
		t.Fatal(err)
	}
	if got.Methods["qris"] != (model.FeeRule{PercentBPS: 70, Flat: 500}) {
		t.Errorf("rules = %+v", got)
	}
}

func TestPostgresPaymentFeeRules(t *testing.T) {
	pool, _ := postgresSettleRepo(t)
	repo := NewPostgresPaymentFeeRepository(pool)

	rules := model.PaymentFeeRules{Methods: map[string]model.FeeRule{
		"qris":    {PercentBPS: 70},
		"cstore":  {Flat: 5000},
		"default": {PercentBPS: 100, Flat: 1000},
	}}
	if err := repo.Update(rules); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get()
	if err != nil {
		t.Fatal(err)
	}
	if got.Methods["qris"].PercentBPS != 70 || got.Methods["cstore"].Flat != 5000 {
		t.Errorf("rules = %+v", got)
	}
	if got.FeeFor(100000, "qris") != 700 {
		t.Errorf("qris fee = %d, want 700", got.FeeFor(100000, "qris"))
	}

	// An empty update must still round-trip as an empty map, not nil.
	if err := repo.Update(model.PaymentFeeRules{}); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get()
	if err != nil {
		t.Fatal(err)
	}
	if got.Methods == nil || len(got.Methods) != 0 {
		t.Errorf("empty methods = %+v", got.Methods)
	}
}
