package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

// Execute the bare context command from the actual native run environment.
func contextCommand(args ...string) ([]byte, error) {
	b, err := exec.Command("agentuse", append([]string{"harness", "context"}, args...)...).CombinedOutput()
	if err != nil {
		return b, fmt.Errorf("context %v: %w: %s", args, err, b)
	}
	return b, nil
}
func contextConversationSpawn(executor, prompt string) ([]byte, error) {
	if err := os.WriteFile("plan.md", []byte("## Assignment\n"+prompt), 0600); err != nil {
		return nil, err
	}
	if b, err := contextCommand("conversation", "plan", "set", "--file", "plan.md"); err != nil {
		return b, err
	}
	if b, err := contextCommand("conversation", "executors"); err != nil {
		return b, err
	}
	return contextCommand("conversation", "create", "--title", "Child execution", "--executor", executor, prompt)
}
func contextConversationReviewNotification(instructions string) ([]byte, error) {
	data, err := contextCommand("conversation", "plan", "get")
	if err != nil {
		return data, err
	}
	var plan agentuse.CoordinationPlan
	if json.Unmarshal(data, &plan) != nil || plan.Markdown == "" {
		return data, fmt.Errorf("missing manager assignment on review")
	}
	match := regexp.MustCompile(`agentuse harness context conversation read ([a-z0-9-]+) --round ([0-9]+)`).FindStringSubmatch(instructions)
	if len(match) != 3 {
		return nil, fmt.Errorf("missing child round reference")
	}
	body, err := contextCommand("conversation", "read", match[1], "--round", match[2])
	if err != nil {
		return nil, err
	}
	var detail agentuse.ConversationDetail
	if err := json.Unmarshal(body, &detail); err != nil {
		return nil, err
	}
	if len(detail.Runs) == 1 && detail.Runs[0].Status == "completed" && detail.Runs[0].Output == "Child execution complete." {
		if _, err := contextCommand("conversation", "resolve", match[1], "--round", match[2]); err != nil {
			return nil, err
		}
	}
	return body, nil
}

func contextItemProof(revise bool) (string, error) {
	data, err := contextCommand("item", "messages")
	if err != nil {
		return "", err
	}
	var messages []agentuse.ItemUpdateSource
	if json.Unmarshal(data, &messages) != nil || len(messages) == 0 {
		return "", fmt.Errorf("missing item source messages")
	}
	source := messages[0].MessageID
	if revise {
		prior, err := contextCommand("item", "read", "--version", "1")
		if err != nil {
			return "", err
		}
		var body agentuse.ItemVersion
		if json.Unmarshal(prior, &body) != nil || body.Version != 1 {
			return "", fmt.Errorf("missing initial body snapshot")
		}
		data, err = contextCommand("item", "updates")
		if err != nil {
			return "", err
		}
		var page agentuse.ItemUpdatePage
		if json.Unmarshal(data, &page) != nil || len(page.Items) != 1 {
			return "", fmt.Errorf("missing initial Update")
		}
		_, err = contextCommand("item", "publish", "--messages", source, "--update", page.Items[0].ID, "Updated verification")
		return "Item Update revised", err
	}
	if _, err = contextCommand("item", "edit-body", "--base-version", "1", "--messages", source, "Confirmed acceptance"); err != nil {
		return "", err
	}
	_, err = contextCommand("item", "publish", "--messages", source, "Initial verification")
	return "Item Update published", err
}
