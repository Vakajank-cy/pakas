package main

import (
	"regexp"
	"sync"
)

var (
	assetRx  = regexp.MustCompile(`(?i)^Zipbox\.exe$`)
	upd      UpdateInfo
	updateMu sync.Mutex
)
