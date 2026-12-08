package model

import "errors"

var (
	ErrUnauthorized        = errors.New("unauthorized")
	ErrForbidden           = errors.New("forbidden")
	ErrRateLimited         = errors.New("rate limit exceeded")
	ErrBudgetExceeded      = errors.New("monthly token budget exceeded")
	ErrCircuitOpen         = errors.New("circuit breaker open")
	ErrProviderUnavailable = errors.New("provider unavailable")
	ErrNotFound            = errors.New("not found")
	ErrInvalidRequest      = errors.New("invalid request")
	ErrServiceUnavailable  = errors.New("service unavailable")
)
