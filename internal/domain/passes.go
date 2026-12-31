package domain

// AppCall lets the kipit app Caller call the kipit app Callee as the people signed in to it: to read, and to Write.
type AppCall struct {
	Caller, Callee string
	Write          bool
}
