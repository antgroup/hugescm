package config

// profiles.go owns the first-run discovery of installed shells. A config
// with no [[terminal.profiles]] gets a built-in set so the terminal has
// something to pick from; once the file names profiles, that list is
// authoritative and discovery stops.

// SeedProfiles fills the built-in profile set when the config carries
// none. It mirrors the kosca model: discovery is a runtime convenience,
// and only an explicit save writes the list to disk.
func SeedProfiles(c *Config) {
	if c == nil || len(c.Terminal.Profiles) > 0 {
		return
	}
	c.Terminal.Profiles = SearchProfiles()
}
