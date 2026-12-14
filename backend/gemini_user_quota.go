package main

import (
	"sync"
	"time"
)

const geminiUserWindow = 24 * time.Hour

var geminiUsers = geminiUserQuota{requests: make(map[string][]time.Time)}

type geminiUserQuota struct {
	mu       sync.Mutex
	requests map[string][]time.Time
}

func (q *geminiUserQuota) take(claims SessionClaims, now time.Time) time.Duration {
	if claims.TenantID == "default" && claims.UserID == "admin" {
		return 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	cutoff := now.Add(-geminiUserWindow)
	for user, requests := range q.requests {
		if !requests[len(requests)-1].After(cutoff) {
			delete(q.requests, user)
		}
	}
	key := claims.TenantID + ":" + claims.UserID
	requests := q.requests[key]
	for len(requests) > 0 && !requests[0].After(cutoff) {
		requests = requests[1:]
	}
	if len(requests) >= 5 {
		return requests[0].Add(geminiUserWindow).Sub(now)
	}
	q.requests[key] = append(requests, now)
	return 0
}
