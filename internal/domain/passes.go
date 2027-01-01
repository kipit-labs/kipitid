package domain

// AppCall lets the kipit app Caller call the kipit app Callee as the people signed in to it: to read, to
// Write too, or in Full: whatever they could there themselves, but for their account. Full has Write.
type AppCall struct {
	Caller, Callee string
	Write, Full    bool
}
