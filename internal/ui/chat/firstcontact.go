package chat

import "github.com/rfizzle/shhh/internal/ui/components"

// firstContact is what a session shows a reader who has not yet said
// anything: the start screen, the persona interview it can open, and the
// offer to scaffold the project. It is embedded in the Model, so its fields
// are promoted and read as they did when they were the Model's own; it is a
// value, copied with the Model every frame, and its pointers are shared by
// copies exactly as they were on the Model. Its methods live beside the
// surfaces that call them (persona.go, scaffold.go, startoffers.go).
type firstContact struct {
	// First contact: what the session already knew about the
	// checkout when it opened, which suggestion the pointer is on, and
	// whether the screen has been spent — a session that has said something
	// to the model is not new again just because /clear emptied it.
	start         *StartInfo
	startFocus    int
	startSpent    bool
	persona       *personaFlow
	personaScreen *components.ProfileScreen
	// startOffers is the start screen's reading at open (startoffers.go).
	startOffers startOffersState
	// scaffold is the project-scaffolding offer and the write behind it
	// (scaffold.go).
	scaffold Scaffold
}
