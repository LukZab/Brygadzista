package core

import (
	"fmt"
	"math/rand"
	"time"
)

// NewEntryID tworzy identyfikator w formacie e_<epoch>_<uid>_<losowa>.
func NewEntryID(now time.Time, uid int64) string {
	return fmt.Sprintf("e_%d_%d_%d", now.Unix(), uid, rand.Intn(1000))
}

// AutoEntryID — identyfikator wpisu automatycznego: auto_<data>_<uid>.
func AutoEntryID(date string, uid int64) string { return fmt.Sprintf("auto_%s_%d", date, uid) }
