package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"golearn/model"
)

// orderCountFixture is one order used by the CountOrders tests. Age is how long
// ago the order was created.
type orderCountFixture struct {
	email  string
	ip     string
	status model.OrderStatus
	age    time.Duration
}

func orderCountFixtures() []orderCountFixture {
	return []orderCountFixture{
		{"a@mail.com", "1.1.1.1", model.OrderStatusPending, 0},
		{"A@Mail.com", "2.2.2.2", model.OrderStatusPending, 0},
		{"b@mail.com", "1.1.1.1", model.OrderStatusExpired, 2 * time.Hour},
		{"c@mail.com", "1.1.1.1", model.OrderStatusExpired, 30 * time.Hour},
		{"", "3.3.3.3", model.OrderStatusPending, 0},
	}
}

// checkOrderCounts asserts the same contract for both repositories.
func checkOrderCounts(t *testing.T, repo OrderRepository, now time.Time) {
	t.Helper()

	tests := []struct {
		name  string
		query OrderCountQuery
		email int
		ip    int
	}{
		{
			name:  "email match is trimmed and case-insensitive",
			query: OrderCountQuery{Email: " a@MAIL.com ", Statuses: []model.OrderStatus{model.OrderStatusPending}},
			email: 2,
		},
		{
			name:  "expired orders by IP",
			query: OrderCountQuery{IP: "1.1.1.1", Statuses: []model.OrderStatus{model.OrderStatusExpired}},
			ip:    2,
		},
		{
			name:  "since limits the expired window",
			query: OrderCountQuery{IP: "1.1.1.1", Statuses: []model.OrderStatus{model.OrderStatusExpired}, Since: now.Add(-24 * time.Hour)},
			ip:    1,
		},
		{
			name:  "empty email is not counted",
			query: OrderCountQuery{IP: "3.3.3.3", Statuses: []model.OrderStatus{model.OrderStatusPending}},
			ip:    1,
		},
		{
			name:  "statuses outside the query are ignored",
			query: OrderCountQuery{IP: "2.2.2.2", Statuses: []model.OrderStatus{model.OrderStatusExpired}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			counts, err := repo.CountOrders(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if counts.ByEmail != tc.email || counts.ByIP != tc.ip {
				t.Errorf("counts = %+v, want email %d ip %d", counts, tc.email, tc.ip)
			}
		})
	}
}

func TestMemoryCountOrders(t *testing.T) {
	repo := NewMemoryOrderRepository()
	now := time.Now()

	for _, fixture := range orderCountFixtures() {
		order := model.UserOrder{
			ID:        uuid.New(),
			Email:     fixture.email,
			ClientIP:  fixture.ip,
			Status:    fixture.status,
			CreatedAt: now.Add(-fixture.age),
		}
		if err := repo.Save(order); err != nil {
			t.Fatalf("save: %v", err)
		}
	}

	checkOrderCounts(t, repo, now)
}

func TestPostgresCountOrders(t *testing.T) {
	pool, repo := postgresSettleRepo(t)
	now := time.Now()

	var nullIP uuid.UUID
	for i, fixture := range orderCountFixtures() {
		order := model.UserOrder{
			ID:        uuid.New(),
			Email:     fixture.email,
			ClientIP:  fixture.ip,
			Status:    fixture.status,
			CreatedAt: now.Add(-fixture.age),
		}
		if err := repo.Save(order); err != nil {
			t.Fatalf("save: %v", err)
		}
		if i == 0 {
			nullIP = order.ID
		}
	}

	checkOrderCounts(t, repo, now)

	// Rows written before the column existed have no address at all; they must
	// not match any IP filter.
	if _, err := pool.Exec(context.Background(), `UPDATE orders SET client_ip = NULL WHERE id = $1`, nullIP); err != nil {
		t.Fatalf("null ip: %v", err)
	}
	counts, err := repo.CountOrders(OrderCountQuery{IP: "1.1.1.1", Statuses: []model.OrderStatus{model.OrderStatusPending}})
	if err != nil {
		t.Fatal(err)
	}
	if counts.ByIP != 0 {
		t.Errorf("ByIP = %d, want 0 (NULL client_ip must not match)", counts.ByIP)
	}
}
