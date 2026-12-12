package prompts

func RenderOwnerSemantic() string { return render("assistant/owner_semantic", nil) }

// OwnerMemoryLine carries only the current preference, never the model's
// private assessments or the text of a superseded instruction.
type OwnerMemoryLine struct {
	Scope, Choice, Condition, Alternative, Reason, ReviewWhen string
	Knowledge                                                 bool
}

func RenderOwnerMemories(lines []OwnerMemoryLine) string {
	return render("assistant/owner_memories", lines)
}
