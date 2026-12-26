package accounts

import "strings"

// SignInThrottled reports whether password failures have triggered a current
// account or source delay. Never expose the account, client address or count.
func (s *Service) SignInThrottled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	for key, f := range s.failures {
		if (strings.HasPrefix(key, "u:") || strings.HasPrefix(key, "s:")) && f.until.After(now) {
			return true
		}
	}
	return false
}
