package main

import (
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

func TestRetryLostConnectionAsksAgainOnce(t *testing.T) {
	calls := 0
	k, err := retryLostConnection(func() (repository.APIKey, error) {
		calls++
		if calls == 1 {
			return repository.APIKey{}, driver.ErrBadConn
		}
		return repository.APIKey{ID: 7}, nil
	})
	if err != nil || k.ID != 7 || calls != 2 {
		t.Errorf("got %+v, %v after %d calls, want the key after 2", k, err, calls)
	}

	calls = 0
	_, err = retryLostConnection(func() (repository.APIKey, error) {
		calls++
		return repository.APIKey{}, driver.ErrBadConn
	})
	if !errors.Is(err, driver.ErrBadConn) || calls != 2 {
		t.Errorf("err = %v after %d calls, want the error after 2", err, calls)
	}

	calls = 0
	_, err = retryLostConnection(func() (repository.APIKey, error) {
		calls++
		return repository.APIKey{}, errors.New("other")
	})
	if err == nil || calls != 1 {
		t.Errorf("err = %v after %d calls, want 1 call for another error", err, calls)
	}
}
