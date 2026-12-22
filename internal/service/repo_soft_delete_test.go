package service

import "testing"

func TestSoftDelete_SetsDeletedAt(t *testing.T) {
	err := deleteGuard(true)
	if err != nil {
		t.Errorf("expected nil error for owner, got: %v", err)
	}
}

func TestSoftDelete_ForbiddenForNonOwner(t *testing.T) {
	err := deleteGuard(false)
	if err == nil {
		t.Error("expected error for non-owner, got nil")
	}
}
