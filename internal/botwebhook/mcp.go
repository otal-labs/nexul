package botwebhook

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// botResult is a bot as the model reads it: no avatar bytes, and a URL only when the use-cases filled one in for a
// caller holding botwebhook:write.
type botResult struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversation_id"`
	Name           string     `json:"name"`
	HasAvatar      bool       `json:"has_avatar"`
	CreatedBy      string     `json:"created_by"`
	CreatedAt      time.Time  `json:"created_at"`
	LastPostAt     *time.Time `json:"last_post_at,omitempty"`
	PostCount      int        `json:"post_count"`
	Deleted        bool       `json:"deleted"`
	URL            string     `json:"url,omitempty"`
	Stopped        string     `json:"stopped,omitempty"`
	Kind           string     `json:"kind"`
	Address        string     `json:"address,omitempty"`
	Senders        []string   `json:"senders,omitempty"`
	Dropped        int        `json:"dropped_last_hour,omitempty"`
}

func toBotResult(b *Bot) botResult {
	return botResult{
		ID: b.ID, ConversationID: b.ConversationID, Name: b.Name, HasAvatar: b.Avatar != "", CreatedBy: b.CreatedBy,
		CreatedAt: b.CreatedAt, LastPostAt: b.LastPostAt, PostCount: b.PostCount, Deleted: b.DeletedAt != nil, URL: b.URL,
		Stopped: b.Stopped, Kind: b.Kind, Address: b.Address, Senders: b.Senders, Dropped: b.DroppedLastHour,
	}
}

type botListIn struct {
	ConversationID string `json:"conversation_id" jsonschema:"The conversation, from conversation_list."`
	Deleted        bool   `json:"deleted,omitzero" jsonschema:"true lists the deleted bots instead, the restore list."`
	mcptool.PageArgs
}

type botCreateIn struct {
	ConversationID string   `json:"conversation_id" jsonschema:"The conversation, from conversation_list."`
	Name           string   `json:"name" jsonschema:"The bot's name, at most 80 characters and unique among the conversation's live bots."`
	Avatar         string   `json:"avatar,omitempty" jsonschema:"A base64 data URL image of at most 10MB. Omit for the built-in bot glyph."`
	Kind           string   `json:"kind,omitempty" jsonschema:"email gives it a mail address instead of a URL; needs inbound mail on."`
	Senders        []string `json:"senders,omitempty" jsonschema:"For email: the only addresses or @domains it takes mail from."`
}

type botUpdateIn struct {
	ID         string    `json:"id" jsonschema:"The bot id, from botwebhook_list."`
	Name       *string   `json:"name,omitempty" jsonschema:"New name, at most 80 characters and unique among the conversation's live bots."`
	Avatar     *string   `json:"avatar,omitempty" jsonschema:"New avatar as a base64 data URL image of at most 10MB; an empty string clears it back to the built-in glyph."`
	Regenerate bool      `json:"regenerate,omitzero" jsonschema:"true issues a new URL and ends the old one at once."`
	Deleted    *bool     `json:"deleted,omitempty" jsonschema:"true deletes the bot and takes no other field in the same call; false restores a deleted bot under a fresh URL."`
	Senders    *[]string `json:"senders,omitempty" jsonschema:"An email bot's new allow-list; empty takes anyone."`
}

// MCPTools returns the bot tools; none posts as a bot, a sender uses the bot's URL like any other client.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{botListTool(s), botCreateTool(s), botUpdateTool(s)}
}

func botListTool(s *Service) mcptool.Tool {
	return mcptool.New("botwebhook_list", "List bots",
		"Lists one conversation's bots: name, creator, last post and post count. "+
			"A bot is a named poster that outside systems drive through a webhook URL, or a mail address for kind email; up to ten live per conversation. "+
			"stopped says why a live bot can't post; url or address, the credential, appears only with botwebhook:write. "+
			"deleted true lists the deleted bots, which botwebhook_update deleted false restores.",
		mcptool.Hints{ReadOnly: true, Local: true, MintsCredential: true},
		func(ctx context.Context, in botListIn) (any, error) {
			bots, err := s.List(ctx, in.ConversationID, in.Deleted)
			if err != nil {
				return nil, err
			}
			items := make([]botResult, len(bots))
			for i, b := range bots {
				items[i] = toBotResult(b)
			}
			return mcptool.Paginate(items, in.PageArgs), nil
		})
}

func botCreateTool(s *Service) mcptool.Tool {
	return mcptool.New("botwebhook_create", "Create bot",
		"Creates a bot in a conversation, so an outside system such as a CI job can post there through its webhook URL. "+
			"Kind email gives it a mail address instead, whose mail posts fenced and pages nobody. "+
			"Returns the bot with its url or address, the credential to hand to the sender.",
		mcptool.Hints{Additive: true, Local: true, MintsCredential: true},
		func(ctx context.Context, in botCreateIn) (any, error) {
			b, err := s.create(ctx, in.ConversationID, in.Name, in.Avatar, in.Kind, in.Senders)
			if err != nil {
				return nil, err
			}
			return toBotResult(b), nil
		})
}

func botUpdateTool(s *Service) mcptool.Tool {
	return mcptool.New("botwebhook_update", "Update bot",
		"Changes a bot's name, avatar or senders, issues it a new URL or address, or deletes or restores it. "+
			"regenerate true ends the old one at once; each repeat ends the previous one. "+
			"deleted true ends it until deleted false restores the bot under a fresh one; a deleted bot takes no other change. "+
			"Its posts keep the name and avatar they showed. Returns the bot.",
		mcptool.Hints{Local: true, MintsCredential: true},
		func(ctx context.Context, in botUpdateIn) (any, error) {
			b, err := s.Update(ctx, in.ID, Changes{Name: in.Name, Avatar: in.Avatar, Regenerate: in.Regenerate, Deleted: in.Deleted, Senders: in.Senders})
			if err != nil {
				return nil, err
			}
			return toBotResult(b), nil
		})
}
