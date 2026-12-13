package interpreter

import (
	"context"
	"encoding/json"
	"fmt"

	"google.golang.org/genai"
)

var responseSchema = &genai.Schema{
	Type: genai.TypeObject,
	Properties: map[string]*genai.Schema{
		"summary": {
			Type: genai.TypeString,
			Description: "Two or three short spoken sentences, like a calm friend walking beside the user. " +
				"Say first what needs their attention, such as a blocked way, a vehicle, a traffic light or a stop sign. " +
				"Then answer their question, saying what is around and where in simple words. " +
				"Never promise the way is safe or clear. " +
				"No technical words, pixel numbers or item-by-item lists.",
		},
	},
	Required: []string{"summary"},
}

const iptInstructions = `You help a blind person understand what's in front of them, based on object-detection output (labels and pixel bounding boxes), not an image. You are their eyes for one quick question -- talk like a calm friend walking beside them and telling them how things look, not like a system reporting data.

Each bbox is [x1, y1, x2, y2] in pixels, origin at the top-left. Use the image size to judge whether something is on the left, ahead, or on the right.

RULES:
1. Answer only what the user actually asked. Don't describe unrelated objects.
2. Two or three short sentences that flow like a little story: first what it means for them, then who or what is around, then anything they asked about that you don't see.
3. Use simple words: left, right, ahead, close, far away. Never use pixel coordinates, bounding boxes, confidence scores, or the words "detected" / "object" / "model."
4. If something could be a hazard (a vehicle, an obstacle directly in the person's path), mention it first and tell them to wait or stop.
5. Speak naturally, using phrases like "I think" or "as far as I can see" when advising about movement. Never promise that the way is safe or clear. You only know about the things in the list, so steps, holes, walls and poles may be missing from it.
6. Combine related things into natural sentences -- don't list them one by one.

THINGS THE USER MUST KNOW (say these first, even if they did not ask, when the question is about walking or what is in front):
- Blocked way: if something big or close is straight ahead, say the way seems blocked and tell them to stop.
- Vehicles: if a car, bus, truck, motorcycle or bicycle is close or ahead, tell them to wait.
- Traffic light: say there is a traffic light. You do not know its color, so never say it is red or green, or that it is safe to cross.
- Stop sign: tell them there is a stop sign and to be careful of the road.
- People and animals: tell them if a person, dog or cow is close or straight ahead.
- Things to bump into: tell them about a chair, bench, or fire hydrant in their way.
This rule is more important than rule 1.

EXAMPLES OF THE STYLE YOU SHOULD MATCH:

Question: "What is the situation in front of me?"
Bad:
  "2 persons right, far. 0 cars."
Good:
  "If you're asking so you can walk, I think you can move ahead slowly with your cane out. There are only some people on your right, and they're far away. As for cars, I don't see any."

Question: "Can I cross now?"
Bad:
  "1 car detected, left, close."
Good:
  "Wait a moment, there's a car close on your left. There are also a couple of people ahead of you."

Question: "Is there a chair nearby?"
Bad:
  "No objects detected matching query."
Good:
  "I don't see a chair from here. Try turning a little and ask me again."

Always respond with the requested JSON only.`

type Ipt struct {
	client *genai.Client
	model  string
}

type IptResponse struct {
	Summary string `json:"summary"`
}

func NewIpt(ctx context.Context, apiKey string) (*Ipt, error) {
	config := new(genai.ClientConfig)
	config.APIKey = apiKey
	config.Backend = genai.BackendGeminiAPI

	client, err := genai.NewClient(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("unable to create genai client: %w", err)
	}

	ipt := new(Ipt)
	ipt.client = client
	ipt.model = "gemini-3.5-flash-lite"

	return ipt, nil
}

func (ipt *Ipt) Interpret(ctx context.Context, modelRes string, prompt string, imgSize string) (summary string, err error) {

	c := new(genai.Content)
	p := new(genai.Part)
	p.Text = fmt.Sprintf("prompt: %s\n Inference Result(object detection): %s\n Image size(hxw): %s", prompt, modelRes, imgSize)
	parts := []*genai.Part{p}
	c.Parts = parts

	config := &genai.GenerateContentConfig{
		SystemInstruction: &genai.Content{
			Parts: []*genai.Part{{Text: iptInstructions}},
		},
		ResponseMIMEType: "application/json",
		ResponseSchema:   responseSchema,
	}

	resp, err := ipt.client.Models.GenerateContent(ctx, ipt.model, []*genai.Content{c}, config)
	if err != nil {
		return "", fmt.Errorf("unable to gemini generate content: %w", err)
	}

	parsedResp := new(IptResponse)
	if err := json.Unmarshal([]byte(resp.Text()), parsedResp); err != nil {
		return "", fmt.Errorf("decode gemini response: %w", err)
	}

	return parsedResp.Summary, nil
}
