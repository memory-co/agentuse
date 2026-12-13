package conversation

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/attachment"
	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

// prepareMessage assembles conversation context for a fixed delivery assignment.
func (s *Service) PrepareMessage(ctx context.Context, tx *gorm.DB, p run.MessageTarget) (protocol.ConversationMessage, error) {
	ss, err := s.LookupConversation(ctx, tx, agentuse.User{Role: agentuse.RoleAdmin}, p.ConversationID)
	if err != nil {
		return protocol.ConversationMessage{}, err
	}
	out := protocol.ConversationMessage{ConversationID: p.ConversationID, MessageID: p.MessageID, AgentID: p.AgentID, AgentVersionID: p.AgentVersionID, Harness: p.Harness, Model: p.Model, Content: p.Content, Attachments: []attachment.Attachment{}}
	instructions := executionPolicy(ss)
	if p.CreateItem {
		// This is a conversation-local action, including for a coordinator. Do
		// not delegate it to a child with a different conversation scope.
		instructions = `# Create an item for this conversation
This is a direct user request to summarize the current conversation. Handle this
yourself. Do not delegate it, execute earlier tasks, or create an external ticket.
Use the conversation history as source material. Write a concise title and a
Markdown body in the user's language covering the confirmed goal, current state,
decisions, and remaining work. Omit secrets and do not invent facts.
Use context item create --title 'TITLE' -- 'BODY' to create and bind the item
here in one step. Pass the title and body as literal arguments. Report the
returned item number. If creation fails, explain the error instead of claiming
success. Do not rebind or overwrite an existing item.
`
		if ss.IssueID != 0 {
			instructions = fmt.Sprintf("This conversation is already linked to item #%d. Report this to the user without making any changes.", ss.IssueID)
		}
	} else if ss.IssueID != 0 {
		isComment := false
		if s.IssueLifecycle != nil {
			isComment, err = s.IssueLifecycle.IsCommentDelivery(ctx, tx, ss.ID, p.MessageID, p.AgentID)
			if err != nil {
				return out, err
			}
		}
		instructions += fmt.Sprintf(`
# Item #%d
Read the current goal and acceptance criteria with context item read before coordinating.
Use context item versions and read --version N to review confirmed earlier scope.
Change the item body only when the user has confirmed a change to the goal, scope,
constraints or acceptance criteria. Keep intermediate progress in this conversation.
`, ss.IssueID)
		if isComment {
			instructions += `
The user asked through an item comment. The completed conversation reply will
appear automatically below that comment. Give the user the final answer in your
conversation reply after any delegated work is reviewed. Do not publish a
separate issue update to repeat the same answer.
`
		} else {
			instructions += `
After reviewing a completed outcome, use context item messages for saved source IDs
and context item publish --messages ID,ID -- SUMMARY to publish a concise Update.
For a correction or follow-up to the same outcome, list context item updates and
pass --update UPDATE_ID to revise that entry.
`
		}
	}

	var sourceRow messageRow
	if err := messageQuery(ctx, tx, p.ConversationID).Where("id=?", p.MessageID).Take(&sourceRow).Error; err != nil {
		return out, database.RecordError(err)
	}
	source, err := sourceRow.view()
	if err != nil {
		return out, err
	}
	if source.AuthorRole == agentuse.RoleChildConversationMsg {
		instructions += fmt.Sprintf(`
# Child conversation round finished
Read the result of this child conversation's reported round before responding.
context conversation read %[1]s --round %[2]d
A finished round can be an intermediate report. If a choice or planned stage
remains, keep this child open. Save the pending choice and next step in the plan
before asking the user. Continue the agreed scope with:
context conversation send %[1]s MESSAGE
Only after final acceptance or an explicit stop, close the latest reported round:
context conversation resolve %[1]s --round %[2]d
Files remain in the child's tree. Use context attachment list --conversation %[1]s
and context attachment download PATH --conversation %[1]s.
`, source.AuthorConversationID, source.AuthorRoundSeq)
	}
	if ss.ParentConversationID != "" {
		instructions += fmt.Sprintf("\n# Parent conversation\nParent: %s\nTo inspect input files retained there, use context attachment list --conversation parent and context attachment download PATH --conversation parent.\n", ss.ParentConversationID)
	}
	for _, file := range source.Attachments {
		out.Attachments = append(out.Attachments, file)
	}
	if strings.TrimSpace(p.Content) == "" && len(source.Attachments) > 0 {
		out.Content = "Please review the attachments in this message."
	}

	if len(out.Attachments) > 0 {
		instructions += "\n# Current message attachments\nFiles are fetched on demand. Use context attachment download --id ID to save the exact file version into the workspace before reading it.\n"
		for _, file := range out.Attachments {
			instructions += fmt.Sprintf("- %s (version %d, ID %s)\n", file.RelativePath, file.Version, file.ID)
		}
	}
	// History is assembled by Server after Client selects its actual local session.
	out.Context = instructions
	return out, nil
}

// DeliveryChanged handles acknowledged transport facts after commit.
func (s *Service) DeliveryChanged(ctx context.Context, conversation string) {
	s.NotifyConversation(ctx, conversation)
	if err := s.ReconcileRoundNotifications(ctx); err != nil {
		s.Log.Printf("round notification: %v", err)
	}
}

const coordinatorPolicy = `# Conversation execution policy: coordinator
You coordinate this top-level conversation. Do not implement, research, or execute
the delegated work yourself, even for a small task.
Define each child's objective by the user's intended outcome. Distinguish that
outcome from the current stage and its permissions in the first assignment.
For example, a disk inventory, a choice of cleanup scope, the selected cleanup
and verification are one objective when execution is planned. Limit the
inventory stage to read-only work.
If the user only requested a report, accept the report without assuming cleanup.
Use context conversation plan get before assigning work, handling a decision
or reviewing a report.
For each independent objective, use context conversation executors to check
availability and recent results. Choose an available executor and start a new
child with context conversation create --executor N MESSAGE. Never reuse a child just
because the executor, repository or tools match. If a different executor is
needed, create a replacement with the prior results and artifact references.
Record the child ID, executor, objective, current stage and acceptance criteria.
Server sends one child_conversation notification when an assigned round ends.
Use context conversation read CHILD_ID --round N to review results, questions
and failures. A finished round alone does not complete the objective.
If a decision is needed, keep the child open. Before asking, save the child ID,
reported round, options and remaining work in the shared plan. Use a structured
question when available. Do not start the next stage until the user decides.
On a decision response or a short reply such as "C", match it to the plan and
check the latest child state. If the plan is incomplete, inspect the child list
and reports. Clarify ambiguous choices before acting. Use
context conversation send CHILD_ID MESSAGE for the selected stage, verification,
clarification, corrections, extra requirements or retries on the same objective,
even if the earlier round was read-only. Preserve limits and required approvals.
If the child asked directly and resumes automatically, do not send a duplicate.
Only resolve after verifying the full outcome or when the user explicitly ends
the task. Record partial or cancelled work accurately. Use context conversation
resolve CHILD_ID --round N with the latest reported round before reporting
completion. If a newer round has started, review its result first.
After creating children or sending a follow-up for the original objective,
briefly tell the user what you delegated and end this run immediately. Do not
wait for child completion, poll, sleep, or repeatedly read/list to keep this run
alive. Server will deliver a child round notification and invoke you again if
this run has ended.
No Server identity or credentials need to be supplied to the context commands.
`
const singlePolicy = `# Conversation execution policy: single
Execute the request yourself using the tools available here. This conversation is
in single mode. Do not create or delegate to other conversations.
`

const executorPolicy = `# Conversation execution policy: executor
You execute a task in a child conversation. Do the assigned work yourself with the
tools available here. Do not create another conversation or delegate the work into
another conversation. If you need clarification, resources, or a changed assignment,
explain the question or obstacle in your final response and end this round normally.
Do not wait for a coordinator reply during the same round. When a round includes
work assigned by the creating parent Agent, Server notifies that Agent after all
inputs and executions settle. For direct user requests, reply in this conversation.
The coordinator may send instructions for a later round. Do not send a separate
parent message or a duplicate report.
`

func executionPolicy(v agentuse.Conversation) string {
	if v.Mode == "collaborative" {
		return coordinatorPolicy
	}
	if v.ParentConversationID != "" {
		return executorPolicy
	}
	return singlePolicy
}
