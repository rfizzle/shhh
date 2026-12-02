package components

// FoldKeep is how many of total rows a body bounded at limit draws before
// its foot, which says how many it swallowed. The foot costs one row, so a
// fold that would swallow exactly one row saves nothing and hides what it
// costs to show: the row is drawn in place of the foot, and the body is whole.
// Every bounded body in the transcript takes its cut from here, so the rule
// is said once (docs/interface/principles.md#fold-never-hide).
func foldRows(rows []string, limit int) (kept []string, hidden int) {
	if limit <= 0 {
		return rows, 0
	}
	kept = rows[:FoldKeep(len(rows), limit)]
	return kept, len(rows) - len(kept)
}

// FoldKeep is the count a bounded body keeps; see foldRows for the rows.
func FoldKeep(total, limit int) int {
	if total-limit == 1 {
		return total
	}
	return min(total, limit)
}
