package service

import (
	"context"
	"strings"
	"time"
)

type githubPageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

func (p githubPageInfo) next() string {
	if !p.HasNextPage {
		return ""
	}
	return p.EndCursor
}

const githubPageSize = 100

// The item cap of decodeAnswer sees only a top-level array, and GraphQL nests its lists.
type githubNodes[T any] []T

func (n *githubNodes[T]) UnmarshalJSON(raw []byte) error {
	return decodeList(raw, githubPageSize, (*[]T)(n))
}

type githubActor struct {
	Type       string `json:"__typename"`
	Login      string `json:"login"`
	DatabaseID int64  `json:"databaseId"`
}

func (a *githubActor) person() sourcePerson {
	if a == nil || a.DatabaseID == 0 {
		return sourceNobody
	}
	login := a.Login
	// REST, which names the authors of everything else, adds this suffix.
	if a.Type == "Bot" && !strings.HasSuffix(login, "[bot]") {
		login += "[bot]"
	}
	return (&githubUser{ID: a.DatabaseID, Login: login}).person()
}

const (
	githubActorFields = `author{__typename login ...on User{databaseId} ...on Bot{databaseId} ...on Organization{databaseId} ...on Mannequin{databaseId}}`
	githubReplyFields = `id body url createdAt updatedAt deletedAt isAnswer isMinimized ` + githubActorFields
	githubReplyPage   = `pageInfo{hasNextPage endCursor}nodes{` + githubReplyFields + `}`
)

type githubReplyNode struct {
	ID          string       `json:"id"`
	Body        string       `json:"body"`
	URL         string       `json:"url"`
	CreatedAt   time.Time    `json:"createdAt"`
	UpdatedAt   time.Time    `json:"updatedAt"`
	DeletedAt   *time.Time   `json:"deletedAt"`
	IsAnswer    bool         `json:"isAnswer"`
	IsMinimized bool         `json:"isMinimized"`
	Author      *githubActor `json:"author"`
}

type githubReplies struct {
	PageInfo githubPageInfo               `json:"pageInfo"`
	Nodes    githubNodes[githubReplyNode] `json:"nodes"`
}

func (n githubReplyNode) reply(number int, parent string) sourceReply {
	return sourceReply{
		sourceComment: sourceComment{
			key: n.ID, number: number, author: n.Author.person(), body: n.Body, created: n.CreatedAt, updated: n.UpdatedAt, url: n.URL,
		},
		parent: parent, answer: n.IsAnswer, deleted: n.DeletedAt != nil, hidden: n.IsMinimized,
	}
}

func (g *githubSource) newestDiscussion(ctx context.Context) (int, error) {
	var data struct {
		Repository struct {
			Discussions struct {
				Nodes githubNodes[struct {
					Number int `json:"number"`
				}] `json:"nodes"`
			} `json:"discussions"`
		} `json:"repository"`
	}
	err := g.graphQL(ctx, `query($owner:String!,$repo:String!){repository(owner:$owner,name:$repo){discussions(first:1,orderBy:{field:CREATED_AT,direction:DESC}){nodes{number}}}}`,
		map[string]any{}, &data)
	if err != nil || len(data.Repository.Discussions.Nodes) == 0 {
		return 0, err
	}
	return data.Repository.Discussions.Nodes[0].Number, nil
}

func (g *githubSource) discussions(ctx context.Context, cursor string) ([]sourceDiscussion, string, error) {
	const query = `query($owner:String!,$repo:String!,$after:String){repository(owner:$owner,name:$repo){discussions(first:50,after:$after,orderBy:{field:CREATED_AT,direction:ASC}){pageInfo{hasNextPage endCursor}nodes{id number title body url createdAt updatedAt closed locked isAnswered category{name isAnswerable}labels(first:100){nodes{name}}poll{question}` + githubActorFields + `}}}}`
	var data struct {
		Repository struct {
			Discussions struct {
				PageInfo githubPageInfo `json:"pageInfo"`
				Nodes    githubNodes[struct {
					ID         string       `json:"id"`
					Number     int          `json:"number"`
					Title      string       `json:"title"`
					Body       string       `json:"body"`
					URL        string       `json:"url"`
					CreatedAt  time.Time    `json:"createdAt"`
					UpdatedAt  time.Time    `json:"updatedAt"`
					Closed     bool         `json:"closed"`
					Locked     bool         `json:"locked"`
					IsAnswered bool         `json:"isAnswered"`
					Author     *githubActor `json:"author"`
					Category   struct {
						Name         string `json:"name"`
						IsAnswerable bool   `json:"isAnswerable"`
					} `json:"category"`
					Labels struct {
						Nodes githubNodes[struct {
							Name string `json:"name"`
						}] `json:"nodes"`
					} `json:"labels"`
					Poll *struct{} `json:"poll"`
				}] `json:"nodes"`
			} `json:"discussions"`
		} `json:"repository"`
	}
	if err := g.graphQL(ctx, query, afterCursor(cursor), &data); err != nil {
		return nil, "", err
	}
	page := data.Repository.Discussions
	out := make([]sourceDiscussion, len(page.Nodes))
	for i, d := range page.Nodes {
		out[i] = sourceDiscussion{
			id: d.ID, number: d.Number, title: d.Title, body: d.Body, url: d.URL, author: d.Author.person(), created: d.CreatedAt, updated: d.UpdatedAt,
			category: d.Category.Name, answerable: d.Category.IsAnswerable, poll: d.Poll != nil, locked: d.Locked || d.Closed && !d.IsAnswered,
		}
		for _, l := range d.Labels.Nodes {
			out[i].labels = append(out[i].labels, l.Name)
		}
	}
	return out, page.PageInfo.next(), nil
}

func afterCursor(cursor string) map[string]any {
	if cursor == "" {
		return map[string]any{}
	}
	return map[string]any{"after": cursor}
}

func (g *githubSource) discussionReplies(ctx context.Context, number int) ([]sourceReply, error) {
	const query = `query($owner:String!,$repo:String!,$number:Int!,$after:String){repository(owner:$owner,name:$repo){discussion(number:$number){comments(first:50,after:$after){pageInfo{hasNextPage endCursor}nodes{` + githubReplyFields + ` replies(first:100){` + githubReplyPage + `}}}}}}`
	start, total := g.received, 0
	return allPages(g.sourceClient, func(cursor string) ([]sourceReply, string, error) {
		var data struct {
			Repository struct {
				Discussion struct {
					Comments struct {
						PageInfo githubPageInfo `json:"pageInfo"`
						Nodes    githubNodes[struct {
							githubReplyNode
							Replies githubReplies `json:"replies"`
						}] `json:"nodes"`
					} `json:"comments"`
				} `json:"discussion"`
			} `json:"repository"`
		}
		vars := afterCursor(cursor)
		vars["number"] = number
		if err := g.graphQL(ctx, query, vars, &data); err != nil {
			return nil, "", err
		}
		page := data.Repository.Discussion.Comments
		var out []sourceReply
		for _, c := range page.Nodes {
			under := c.Replies.Nodes
			if next := c.Replies.PageInfo.next(); next != "" {
				more, err := g.moreReplies(ctx, c.ID, next)
				if err != nil {
					return nil, "", err
				}
				under = append(under, more...)
			}
			if total += 1 + len(under); total > sourceMaxPerThing || g.received-start > sourceMaxListBytes {
				return nil, "", errSourceTooLarge
			}
			top := c.reply(number, "")
			top.replies = len(under)
			out = append(out, top)
			for _, r := range under {
				out = append(out, r.reply(number, c.ID))
			}
		}
		return out, page.PageInfo.next(), nil
	})
}

func (g *githubSource) moreReplies(ctx context.Context, comment, after string) ([]githubReplyNode, error) {
	const query = `query($id:ID!,$after:String){node(id:$id){...on DiscussionComment{replies(first:100,after:$after){` + githubReplyPage + `}}}}`
	return allPages(g.sourceClient, func(cursor string) ([]githubReplyNode, string, error) {
		if cursor == "" {
			cursor = after
		}
		var data struct {
			Node struct {
				Replies githubReplies `json:"replies"`
			} `json:"node"`
		}
		err := g.graphQL(ctx, query, map[string]any{"id": comment, "after": cursor}, &data)
		return data.Node.Replies.Nodes, data.Node.Replies.PageInfo.next(), err
	})
}

func (g *githubSource) renderedBody(ctx context.Context, id string) (string, error) {
	var data struct {
		Node struct {
			HTML string `json:"bodyHTML"`
		} `json:"node"`
	}
	err := g.graphQL(ctx, `query($id:ID!){node(id:$id){...on Discussion{bodyHTML} ...on DiscussionComment{bodyHTML}}}`, map[string]any{"id": id}, &data)
	return data.Node.HTML, err
}
