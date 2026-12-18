package planqueue

// resetStateForTest clears the runner state in place (goroutines may still
// hold st).
func resetStateForTest() {
	fresh := newState()
	st.mu.Lock()
	st.owned, st.wait, st.tries = fresh.owned, fresh.wait, fresh.tries
	st.skipLogged, st.recovered = fresh.skipLogged, fresh.recovered
	st.mu.Unlock()
}
