package serverupdate

// SelfUpdate turns on Jean's update channels: the desktop MyGo updater, the
// server-latest.json check and install of jean-server, and the manual
// release notice. The fork (naxa1ka/jean) keeps it off. All channels read
// upstream coollabsio/jean releases, and an upstream build drops the fork's
// persisted data (marks, groups, pool, plan queue, archive) on its next
// save. Update the fork by building it again from source. Tests of the
// update flows turn it on.
var SelfUpdate = false

// ForkRefusal is the reason shown when SelfUpdate is off, or "".
func ForkRefusal() string {
	if SelfUpdate {
		return ""
	}
	product := "This Jean"
	if isHeadlessHost() {
		product = "This jean-server"
	}
	return product + " is a fork build, so it does not install upstream Jean updates. Build the fork again from source to update it."
}
