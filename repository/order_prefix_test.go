package repository

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"golearn/model"
)

func TestMemoryFindByIDPrefix(t *testing.T) {
	repo := NewMemoryOrderRepository()

	order := model.UserOrder{
		ID:        uuid.New(),
		Email:     "b@mail.com",
		Status:    model.OrderStatusPending,
		CreatedAt: time.Now(),
	}
	if err := repo.Save(order); err != nil {
		t.Fatalf("save: %v", err)
	}

	matches, err := repo.FindByIDPrefix(order.ID.String()[:8])
	if err != nil {
		t.Fatalf("find by prefix: %v", err)
	}
	if len(matches) != 1 || matches[0].ID != order.ID {
		t.Fatalf("matches = %+v, want the order", matches)
	}

	if _, err := repo.FindByIDPrefix(strings.Repeat("0", 8)); err == nil {
		t.Fatal("expected an error for an unknown prefix")
	}
}

// TestPostgresFindByIDPrefix runs against the service database in CI.
func TestPostgresFindByIDPrefix(t *testing.T) {
	_, repo := postgresSettleRepo(t)

	order := seedPostgresOrder(t, repo, model.OrderStatusPending, []model.Item{
		{ID: 1, NameItem: "A", Price: 1000, Qty: 1, TotalPrice: 1000},
	}, time.Minute)

	matches, err := repo.FindByIDPrefix(order.ID.String()[:8])
	if err != nil {
		t.Fatalf("find by prefix: %v", err)
	}
	if len(matches) != 1 || matches[0].ID != order.ID {
		t.Fatalf("matches = %+v, want the order", matches)
	}

	if _, err := repo.FindByIDPrefix("00000000"); err == nil {
		t.Fatal("expected an error for an unknown prefix")
	}
}
