package main

import (
	"regexp"
	"sync"
)

var (
	assetRx  = regexp.MustCompile(`(?i)^Pakas\.exe$`)
	upd      UpdateInfo
	updateMu sync.Mutex
)
