package main

// Optional release settings already have runtime defaults. There is no legacy
// shape to migrate: leave absent keys and explicit project policy untouched.
// Init, the schemas and examples still advertise the defaults for new projects.
func cfxMVPReleaseRules() []cfxRule {
	return nil
}
