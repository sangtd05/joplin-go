package model

import (
	"encoding/json"
	"fmt"
	"joplin-go/internal/apperr"
	"regexp"
)

var lockClientIDRegexp = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

const maxLocksPerUser = 50

func (s *Service) AllLocks(userID string) ([]Lock, error) {
	v, ok, err := KVValue(s.DB, "locks::"+userID)
	if err != nil {
		return nil, err
	}
	if !ok || v == "" {
		return []Lock{}, nil
	}
	locks := []Lock{}
	if err := json.Unmarshal([]byte(v), &locks); err != nil {
		return nil, err
	}
	return locks, nil
}

func validateLock(lockType, clientType int, clientID string) error {
	if lockType != LockTypeSync && lockType != LockTypeExclusive {
		return apperr.Unprocessable(fmt.Sprintf("Invalid lock type: %d", lockType))
	}
	if clientType != LockClientTypeDesktop && clientType != LockClientTypeMobile && clientType != LockClientTypeCli {
		return apperr.Unprocessable(fmt.Sprintf("Invalid lock client type: %d", clientType))
	}
	if !lockClientIDRegexp.MatchString(clientID) {
		return apperr.Unprocessable("Invalid client ID")
	}
	return nil
}

func lockIsActive(l Lock, now, ttl int64) bool {
	return now-l.UpdatedTime < ttl
}

func activeLock(locks []Lock, now, ttl int64, lockType int, clientType *int, clientID *string) *Lock {
	for i := range locks {
		l := &locks[i]
		if !lockIsActive(*l, now, ttl) || l.Type != lockType {
			continue
		}
		if lockType == LockTypeExclusive {
			return l
		}
		if clientType != nil && l.ClientType != *clientType {
			continue
		}
		if clientID != nil && l.ClientID != *clientID {
			continue
		}
		return l
	}
	return nil
}

func expireLocks(locks []Lock, now, ttl int64) []Lock {
	out := make([]Lock, 0, len(locks))
	for _, l := range locks {
		if l.UpdatedTime > now-ttl {
			out = append(out, l)
		}
	}
	return out
}

func parseLocks(value string) []Lock {
	locks := []Lock{}
	if value == "" {
		return locks
	}
	_ = json.Unmarshal([]byte(value), &locks)
	return locks
}

func (s *Service) AcquireLock(userID string, lockType, clientType int, clientID string) (*Lock, error) {
	if err := validateLock(lockType, clientType, clientID); err != nil {
		return nil, err
	}

	var output *Lock
	key := "locks::" + userID

	err := s.kvReadThenWrite(key, func(current string, exists bool) (string, error) {
		now := nowMs()
		locks := expireLocks(parseLocks(current), now, defaultLockTTL)

		if lockType == LockTypeSync {
			if ex := activeLock(locks, now, defaultLockTTL, LockTypeExclusive, nil, nil); ex != nil {
				return "", apperr.ConflictCode(fmt.Sprintf("Cannot acquire lock because there is already an exclusive lock for client: %d #%s", ex.ClientType, ex.ClientID), apperr.CodeHasExclusiveLock)
			}
			syncLock := activeLock(locks, now, defaultLockTTL, LockTypeSync, &clientType, &clientID)
			if syncLock != nil {
				output = &Lock{ID: syncLock.ID, Type: syncLock.Type, ClientType: syncLock.ClientType, ClientID: syncLock.ClientID, UpdatedTime: now}
				for i := range locks {
					if locks[i].ID == syncLock.ID {
						locks[i] = *output
					}
				}
			} else {
				if len(locks) >= maxLocksPerUser {
					return "", apperr.Conflict(fmt.Sprintf("Cannot acquire lock because there are already %d active locks", len(locks)))
				}
				output = &Lock{ID: uuidgen(), Type: LockTypeSync, ClientType: clientType, ClientID: clientID, UpdatedTime: now}
				locks = append(locks, *output)
			}
		} else {
			if ex := activeLock(locks, now, defaultLockTTL, LockTypeExclusive, nil, nil); ex != nil {
				if ex.ClientID == clientID {
					filtered := locks[:0]
					for _, l := range locks {
						if l.ID != ex.ID {
							filtered = append(filtered, l)
						}
					}
					locks = filtered
					output = &Lock{ID: ex.ID, Type: ex.Type, ClientType: ex.ClientType, ClientID: ex.ClientID, UpdatedTime: now}
					locks = append(locks, *output)
				} else {
					return "", apperr.ConflictCode(fmt.Sprintf("Cannot acquire lock because there is already an exclusive lock for client: %d #%s", ex.ClientType, ex.ClientID), apperr.CodeHasExclusiveLock)
				}
			} else {
				syncLock := activeLock(locks, now, defaultLockTTL, LockTypeSync, nil, nil)
				if syncLock != nil {
					if syncLock.ClientID == clientID {
						filtered := locks[:0]
						for _, l := range locks {
							if l.ID != syncLock.ID {
								filtered = append(filtered, l)
							}
						}
						locks = filtered
					} else {
						return "", apperr.ConflictCode(fmt.Sprintf("Cannot acquire exclusive lock because there is an active sync lock for client: %d #%s", syncLock.ClientType, syncLock.ClientID), apperr.CodeHasSyncLock)
					}
				}
				output = &Lock{ID: uuidgen(), Type: LockTypeExclusive, ClientType: clientType, ClientID: clientID, UpdatedTime: now}
				locks = append(locks, *output)
			}
		}

		b, err := json.Marshal(locks)
		if err != nil {
			return "", err
		}
		return string(b), nil
	})
	if err != nil {
		return nil, err
	}
	return output, nil
}

func (s *Service) ReleaseLock(userID string, lockType, clientType int, clientID string) error {
	if err := validateLock(lockType, clientType, clientID); err != nil {
		return err
	}
	key := "locks::" + userID
	return s.kvReadThenWrite(key, func(current string, exists bool) (string, error) {
		now := nowMs()
		locks := expireLocks(parseLocks(current), now, defaultLockTTL)
		out := make([]Lock, 0, len(locks))
		for _, l := range locks {
			if l.Type == lockType && l.ClientType == clientType && l.ClientID == clientID {
				continue
			}
			out = append(out, l)
		}
		b, err := json.Marshal(out)
		if err != nil {
			return "", err
		}
		return string(b), nil
	})
}

func LockNameToObject(name string) (int, int, string, error) {
	parts := splitN(name, "_", 3)
	if len(parts) < 3 {
		return 0, 0, "", apperr.Unprocessable("Invalid lock name")
	}
	lockType, err1 := parseIntStrict(parts[0])
	clientType, err2 := parseIntStrict(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, "", apperr.Unprocessable("Invalid lock name")
	}
	return lockType, clientType, parts[2], nil
}
