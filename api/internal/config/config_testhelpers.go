package config

import "github.com/ilyakaznacheev/cleanenv"

// readTestConfig is a small helper that bypasses the MustLoad singleton so
// tests can parse a config into a local struct without polluting the global.
func readTestConfig(path string, dst *Config) error {
	return cleanenv.ReadConfig(path, dst)
}
