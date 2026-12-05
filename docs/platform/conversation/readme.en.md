## Conversation design

A Conversation is the dialogue shared by people and Agents in a workspace. The Explore and Issue interfaces can open the same Conversation. Both entry points write messages to its shared record.

### Dialogue, rounds, and execution

| Object | Responsibility |
| --- | --- |
| Conversation | Stores identity, title, mode, and parent-child relationships |
| Message | Stores a contribution, explicit recipients, and attachment references |
| Round | Tracks one round of work and fixes its message range when it ends |
| Run | Tracks execution accepted by a Client, including its state, inputs, and result |

Messages addressed to an Agent trigger execution. A message is saved first, and the Client reports the Run when it accepts the input. A running Agent can accept further inputs. Completed rounds can be revisited by their fixed message ranges while the conversation continues.

### Child conversations and Issue binding

Collaborative mode lets a coordinating Agent delegate work to child conversations. The parent receives notifications for rounds initiated by the coordinator. Messages a user sends directly to a child conversation stay in that conversation.

Issues and Conversations can exist independently. Binding requires the same workspace and owner, and creates an exclusive one-to-one relationship. The Issue’s open or closed state governs whether the bound conversation can dispatch more work. Runs retain their own execution states. Child Issues and child execution conversations form separate hierarchies.

### Related docs

- [How to use Explore](../../server/explorer/use/readme.en.md)
- [Explore data structure](../../server/explorer/schema/readme.en.md)
- [How to use Issues](../../server/issues/use/readme.en.md)
