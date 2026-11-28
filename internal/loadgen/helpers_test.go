package loadgen

import "github.com/Deepak1365/relayguard/internal/sim"

func simDefault(customers int) sim.Config {
	cfg := sim.DefaultConfig()
	cfg.Customers = customers
	return cfg
}
