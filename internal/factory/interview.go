package factory

import (
	"encoding/json"
	"strings"
)

func genericInterviewAnswer(raw json.RawMessage) bool {
	var reply struct {
		Reply  string `json:"reply"`
		Answer string `json:"answer"`
	}
	_ = json.Unmarshal(raw, &reply)
	text := strings.ToLower(first(reply.Reply, reply.Answer, string(raw)))
	return len(raw) == 0 || string(raw) == "null" || string(raw) == `{}` || string(raw) == `""` || strings.Contains(text, "ask me about") || strings.HasPrefix(text, "at 09:") || strings.Contains(text, "most tickets are simple")
}

func focusedFollowup(question string) string {
	for _, clause := range []string{"R1", "R2", "R3", "R4", "R5", "R6", "R7", "R8", "R9", "R10", "R11", "R12"} {
		if strings.Contains(question, clause+" ") {
			return "Please explain " + clause + " only."
		}
	}
	if strings.Contains(strings.ToLower(question), "approval") {
		return "Which refunds need approval?"
	}
	return "Please answer this specific question: " + question
}

func relevantInterviewAnswer(question string, raw json.RawMessage) bool {
	if genericInterviewAnswer(raw) {
		return false
	}
	text := strings.ToUpper(string(raw))
	for _, clause := range []string{"R1", "R2", "R3", "R4", "R5", "R6", "R7", "R8", "R9", "R10", "R11", "R12"} {
		if strings.Contains(question, clause+" ") && strings.Contains(text, "R") {
			// Explicitly citing a different clause is evidence of a mismatched answer.
			for _, other := range []string{"R1 ", "R2 ", "R3 ", "R4 ", "R5 ", "R6 ", "R7 ", "R8 ", "R9 ", "R10 ", "R11 ", "R12 "} {
				if strings.Contains(text, other) {
					return strings.Contains(text, clause+" ")
				}
			}
		}
	}
	return true
}
