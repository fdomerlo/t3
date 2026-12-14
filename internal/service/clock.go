package service

import "time"

type Clock func() time.Time

func defaultClock() time.Time {
	return time.Now().UTC()
}
