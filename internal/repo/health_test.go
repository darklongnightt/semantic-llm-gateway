package repo

import (
	"context"
	"errors"
	"testing"
)

func TestHealthRepo_Ping(t *testing.T) {
	tests := []struct {
		name    string
		repo    *HealthRepo
		wantErr error
	}{
		{
			name:    "nil pool returns error",
			repo:    NewHealthRepo(nil),
			wantErr: errNilPool,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.repo.Ping(context.Background())
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Ping() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
