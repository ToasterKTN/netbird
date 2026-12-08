// Package relayenv reads the NB_FORCE_RELAY environment override. It lives
// outside client/internal/peer so that profilemanager (and with it the desktop
// UI) can read the override without linking the peer connection stack.
package relayenv

import (
	"os"
	"runtime"
	"strconv"

	log "github.com/sirupsen/logrus"
)

// EnvKeyNBForceRelay forces relayed connections when set to a true value.
const EnvKeyNBForceRelay = "NB_FORCE_RELAY"

// ForceRelayFromEnv reports the NB_FORCE_RELAY value of this process and
// whether it is set at all, so a set value can win over the profile setting.
// The JS build has no direct connections and always relays.
func ForceRelayFromEnv() (forced, set bool) {
	if runtime.GOOS == "js" {
		return true, true
	}
	val := os.Getenv(EnvKeyNBForceRelay)
	if val == "" {
		return false, false
	}
	forced, err := strconv.ParseBool(val)
	if err != nil {
		log.Warnf("failed to parse %s: %v", EnvKeyNBForceRelay, err)
		return false, false
	}
	return forced, true
}
