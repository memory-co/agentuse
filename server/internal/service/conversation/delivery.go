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
Use agentuse harness context item create --title 'TITLE' -- 'BODY' to create and bind the item
here in one step. Pass the title and body as literal arguments. Report the
returned item number. If creation fails, explain the error instead of claiming
success. Do not rebind or overwrite an existing item.
`
		if ss.ItemID != 0 {
			instructions = fmt.Sprintf("This conversation is already linked to item #%d. Report this to the user without making any changes.", ss.ItemID)
		}
	} else if ss.ItemID != 0 {
		isComment := false
		if s.ItemLifecycle != nil {
			isComment, err = s.ItemLifecycle.IsCommentDelivery(ctx, tx, ss.ID, p.MessageID, p.AgentID)
			if err != nil {
				return out, err
			}
		}
		instructions += fmt.Sprintf(`
# Item #%d
Read the current goal and acceptance criteria with agentuse harness context item read before coordinating.
Use agentuse harness context item versions and read --version N to review confirmed earlier scope.
Change the item body only when the user has confirmed a change to the goal, scope,
constraints or acceptance criteria. Keep intermediate progress in this conversation.
`, ss.ItemID)
		if isComment {
			instructions += `
The user asked through an item comment. The completed conversation reply will
appear automatically below that comment. Give the user the final answer in your
conversation reply after any delegated work is reviewed. Do not publish a
separate item update to repeat the same answer.
`
		} else {
			instructions += `
After reviewing a completed outcome, use agentuse harness context item messages for saved source IDs
and agentuse harness context item publish --messages ID,ID -- SUMMARY to publish a concise Update.
For a correction or follow-up to the same outcome, list agentuse harness context item updates and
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
agentuse harness context conversation read %[1]s --round %[2]d
If the child's original objective is met, mark it resolved.
agentuse harness context conversation resolve %[1]s --round %[2]d
Files remain in the child's tree. Use agentuse harness context attachment list --conversation %[1]s
and agentuse harness context attachment download PATH --conversation %[1]s.
`, source.AuthorConversationID, source.AuthorRoundSeq)
	}
	if ss.ParentConversationID != "" {
		instructions += fmt.Sprintf("\n# Parent conversation\nParent: %s\nTo inspect input files retained there, use agentuse harness context attachment list --conversation parent and agentuse harness context attachment download PATH --conversation parent.\n", ss.ParentConversationID)
	}
	for _, file := range source.Attachments {
		out.Attachments = append(out.Attachments, file)
	}
	if strings.TrimSpace(p.Content) == "" && len(source.Attachments) > 0 {
		out.Content = "Please review the attachments in this message."
	}

	if len(out.Attachments) > 0 {
		instructions += "\n# Current message attachments\nFiles are fetched on demand. Use agentuse harness context attachment download --id ID to save the exact file version into the workspace before reading it.\n"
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
Each child conversation is dedicated to one original objective and its deliverables.
Before delegating, decide whether the request continues that original objective.
For every new independent objective, you must use agentuse harness context conversation create to
start a new child. Never repurpose an existing child for a different objective,
even when the Agent, repository, or tools are the same, or the child is idle or
has finished its work. You may assign the same executor to multiple children.
Use agentuse harness context conversation executors to check your Agent's configured executors,
availability and recent results in this conversation. Choose an available
executor for the task, then use agentuse harness context conversation create --executor N MESSAGE.
Record each child ID with its objective and selected executor.
Use agentuse harness context conversation send CHILD_ID
MESSAGE only for clarification, additional requirements, corrections, review
feedback, or retries that serve that child's original objective. If a different
executor is needed, create a child with that executor and include the relevant
task context and prior results. If the scope is
unclear, prefer a new child and include the relevant facts and artifact references
in its initial assignment instead of inheriting an unrelated execution context.
Server sends one child_conversation notification when a child round containing
work you assigned completes. Read the reported round with agentuse harness context conversation
read CHILD_ID --round N. Review its results, unresolved questions, and failures
against the original objective. If the objective is met, run agentuse harness context conversation
resolve CHILD_ID --round N before reporting completion. Use the reported round
number. If a newer round has started, handle that round's result before trying
again. For work that is still open, respond or send follow-up for the same
objective. Create a new child for an independent objective.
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
