package main

import (
	"context"

	"github.com/rijojohn85/goagent/claude"
)

type Chat struct {
	sender  messageSender
	history []claude.Message
}

func (c *Chat) ask(ctx context.Context, question string) (*claude.Response, error) {

	contentBlock := claude.TextBlock(question)
	message := claude.Message{
		Role:    claude.RoleUser,
		Content: []claude.ContentBlock{contentBlock},
	}
	c.history = append(c.history, message)
	req := claude.Request{
		Model:     model,
		MaxTokens: maxTokens,
		Messages:  c.history,
		System:    systemPrompt,
	}

	response, err := c.sender.Send(ctx, req)
	if err != nil {
		c.history = c.history[:len(c.history)-1] // remove the last message on error
		return nil, err
	}
	c.history = append(c.history, claude.Message{
		Role:    claude.RoleAssistant,
		Content: response.Content,
	})
	return response, err
}
