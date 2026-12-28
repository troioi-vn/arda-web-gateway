package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The handshake advertises the candidate version. The protocol below
// must remain compatible with existing clients.
func TestMCPVersion(t *testing.T) {
	a := newAgent(t)
	server := a.client.InitializeResult().ServerInfo
	if server.Name != "arda" || server.Version != "0.7.0" {
		t.Fatal(server)
	}
}

// This fixture is from the offline 0.3.32 server. Fingerprint the canonical
// schema per tool (including descriptions), but keep actual replies readable.
func TestMCPContract(t *testing.T) {
	a := newAgent(t)
	list, err := a.client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	fixtures := args{}
	for _, tool := range list.Tools {
		// Compare the original contract byte for byte after checking the
		// additive wait conditions and current vision output.
		if tool.Name == "arda_read" {
			schema := tool.InputSchema.(args)
			props := schema["properties"].(args)["until"].(args)["properties"].(args)
			for _, key := range []string{"quest_ready", "zone_reset", "stun_ends", "item_broken"} {
				if props[key].(args)["type"] != "boolean" {
					t.Fatalf("missing boolean until.%s", key)
				}
				delete(props, key)
			}
			down := props["incapacitated"].(args)
			if down["description"] != "HP is at zero or below, or the character is unconscious or dies. A temporary stun with health left is state.stunned, see stun_ends." {
				t.Fatal(down)
			}
			down["description"] = "The character is stunned, unconscious or dies."
		}
		if tool.Name == "arda_send" {
			props := tool.InputSchema.(args)["properties"].(args)
			if props["require_fight"].(args)["type"] != "boolean" {
				t.Fatal("missing require_fight")
			}
			delete(props, "require_fight")
			if props["require_target"].(args)["type"] != "string" {
				t.Fatal("missing require_target")
			}
			delete(props, "require_target")
			stops := props["stop_on"].(args)["properties"].(args)
			if stops["item_broken"].(args)["type"] != "boolean" {
				t.Fatal("missing stop_on.item_broken")
			}
			delete(stops, "item_broken")
		}
		if tool.Name == "arda_read" || tool.Name == "arda_send" {
			props := tool.OutputSchema.(args)["properties"].(args)
			if props["vision"].(args)["type"] != "string" {
				t.Fatal("missing vision")
			}
			delete(props, "vision")
			// Copilots on the public gateway learn that the player has left.
			if away := props["player_away"].(args)["properties"].(args); len(away) != 1 || away["closes_in_seconds"].(args)["type"] != "integer" {
				t.Fatal("missing player_away", away)
			}
			delete(props, "player_away")
			if hidden := props["hidden_input"].(args)["properties"].(args); len(hidden) != 3 || hidden["asks"].(args)["type"] != "string" {
				t.Fatal("missing hidden_input", hidden)
			}
			delete(props, "hidden_input")
			if target := props["target"].(args)["properties"].(args); len(target) != 4 || target["token"].(args)["type"] != "string" {
				t.Fatal("missing target", target)
			}
			delete(props, "target")
			stateProps := props["state"].(args)["properties"].(args)
			check := stateProps["weapon_check"].(args)["properties"].(args)
			if check["received_at"].(args)["type"] != "string" || check["last_room"].(args)["type"] != "string" {
				t.Fatal("missing weapon check fields")
			}
			delete(stateProps, "weapon_check")
			if items := stateProps["item_check"].(args)["properties"].(args); len(items) != 3 {
				t.Fatal("missing item check fields", items)
			}
			delete(stateProps, "item_check")
			if fmt.Sprint(stateProps["riding"].(args)["type"]) != "[null boolean]" || stateProps["riding_seen_at"].(args)["type"] != "string" {
				t.Fatal("missing riding", stateProps["riding"])
			}
			if fmt.Sprint(stateProps["stunned"].(args)["type"]) != "[null boolean]" || stateProps["stunned_seen_at"].(args)["type"] != "string" {
				t.Fatal("missing stunned", stateProps["stunned"])
			}
			delete(stateProps, "stunned")
			delete(stateProps, "stunned_seen_at")
			steps := props["batch"].(args)["properties"].(args)
			if fmt.Sprint(steps["helpless"].(args)["type"]) != "[null array]" {
				t.Fatal("missing batch.helpless", steps["helpless"])
			}
			delete(steps, "helpless")
			// Darkness adds values and words, never a field.
			for _, change := range []struct {
				node       args
				words, old string
			}{
				{steps["reply_outcome"].(args), " room_shown means a titled room, dark means that смотреть met darkness here, so the place is unknown.", ""},
				{steps["reply_outcome"].(args), " window_view means that the text describes a place behind a window and we did not move.", ""},
				{steps["reply_outcome"].(args), " spell_failed means that the game refused a spell other than recall.", ""},
				{steps["reply_outcome"].(args), " style_set and style_failed say whether the game switched to the requested fighting style.", ""},
				{props["reply_outcome"].(args), " An ordinary send with wait_ms sets it only when the game refused one of its spells: recall_fizzled or recall_blocked for колд возврат, spell_failed for another.", ""},
				{steps["reasons"].(args), "repeat_limit, queue_full, dark (смотреть met darkness, so nothing after it was sent), not_fighting (require_fight: no fight is on, or the game refused the last sent line for that reason) or fight_unknown (require_fight: the last game output does not prove a fight). With require_target also target_changed (another opponent, or nothing proves that it is the same one, even under the same name), target_unknown (a fight, but the opponent is unseen), target_foreign (the token is from another session) or target_invalid (this session never gave out that token). None of them sends a line.", "repeat_limit or queue_full."},
				{props["batch"].(args), ", or of an ordinary send cut short because смотреть met darkness.", "."},
			} {
				text := change.node["description"].(string)
				if !strings.Contains(text, change.words) {
					t.Fatal(text)
				}
				change.node["description"] = strings.Replace(text, change.words, change.old, 1)
			}
			delete(stateProps, "riding")
			delete(stateProps, "riding_seen_at")
			position := stateProps["position"].(args)
			if position["description"] != "standing, sitting, resting, sleeping, fighting, unconscious or unknown. Riding keeps standing, see riding." {
				t.Fatal(position)
			}
			position["description"] = "standing, resting, sleeping, fighting, unconscious or unknown"
			zone := stateProps["zone"].(args)["properties"].(args)
			if zone["name"].(args)["type"] != "string" || zone["received_at"].(args)["type"] != "string" {
				t.Fatal("missing zone observation")
			}
			delete(stateProps, "zone")
			// 0.5.35 adds the mark of a view through a window.
			seen := stateProps["window_view"].(args)
			if !strings.Contains(seen["description"].(string), "through a window") || len(seen["properties"].(args)) != 2 {
				t.Fatal("missing window_view", seen)
			}
			delete(stateProps, "window_view")
			view := stateProps["room"].(args)["properties"].(args)
			if fmt.Sprint(view["windows"].(args)["type"]) != "[null array]" {
				t.Fatal("missing room.windows", view["windows"])
			}
			delete(view, "windows")
		}
		if tool.Name == "arda_read" || tool.Name == "arda_send" || tool.Name == "arda_ack" {
			out := tool.OutputSchema.(args)["properties"].(args)
			danger := out["danger"].(args)["properties"].(args)
			for key, kind := range map[string]string{"climb_loss_id": "integer", "last_drop": "integer", "last_drop_context": "string", "loss_pattern": "string"} {
				if danger[key].(args)["type"] != kind {
					t.Fatalf("bad danger.%s", key)
				}
				delete(danger, key)
			}
			// Only the documented spell names changed. Keep checking all other
			// words and the entire original schema, including required fields.
			oldDescription := func(node args, current, old string) {
				text := node["description"].(string)
				if !strings.Contains(text, current) {
					t.Fatal(text)
				}
				node["description"] = strings.Replace(text, current, old, 1)
			}
			if spells, ok := out["spells"].(args); ok {
				oldDescription(spells, "доспех, плавать, закаменеть and подводное дыхание in this session. The last two are known only from lists of effects.", "доспех and плавать in this session.")
			}
			unread := out["unread"].(args)["properties"].(args)
			oldDescription(unread["evicted_alerts"].(args), "non-armour expirations", "плавать expiration")
			event := unread["events"].(args)["items"].(args)["properties"].(args)
			if event["cause"].(args)["type"] != "string" {
				t.Fatal("missing alert cause")
			}
			delete(event, "cause")
			for _, node := range []args{event, unread["evicted_alerts"].(args)["items"].(args)["properties"].(args),
				unread["evicted_water"].(args)["items"].(args)["properties"].(args), unread["evicted_effect"].(args)["properties"].(args)} {
				if node["item"].(args)["type"] != "string" {
					t.Fatal("missing item", node)
				}
				delete(node, "item")
			}
			effect := event["effect"].(args)
			oldDescription(effect, "by default доспех, закаменеть or плавать", "доспех or плавать")
			if key := map[string]string{"arda_read": "until", "arda_send": "stop_on"}[tool.Name]; key != "" {
				props := tool.InputSchema.(args)["properties"].(args)[key].(args)["properties"].(args)
				oldDescription(props["effect_expired"].(args), "A catalogued spell expired (by default доспех, закаменеть or плавать).", "The доспех or плавать spell expired.")
			}
		}
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		fixtures[tool.Name] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	call := func(label, name string, in args) args {
		t.Helper()
		res, err := a.client.CallTool(t.Context(), &mcp.CallToolParams{Name: "arda_" + name, Arguments: in})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %v", label, err, res)
		}
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var obj args
		if err := json.Unmarshal(raw, &obj); err != nil {
			t.Fatal(err)
		}
		if obj["vision"] != "blinded" {
			t.Fatalf("%s lost the explicit blindness: %v", label, obj["vision"])
		}
		delete(obj, "vision")
		if foe, ok := obj["target"].(args); ok && (foe["token"] != a.id+":1" || foe["opponent"] != "Волк" || foe["condition"] != "ранен") {
			t.Fatal(label, foe)
		}
		if _, ok := obj["target"]; ok != (label == "stop" || label == "wake") {
			t.Fatal(label, "target", obj["target"])
		}
		delete(obj, "target")
		fixtures[label] = obj
		return obj
	}
	calm := prompt(102, 80, "")
	cursor := a.settle("Зал.\nВыходы: юг." + calm)
	a.upstream.SetResponse("юг", "Вы ослепли!"+prompt(94, 79, "Волк:ранен"))
	call("stop", "send", args{"session_id": a.id, "commands": []string{"юг", "север"}, "wait_ms": 2000, "stop_on": args{"blinded": true}})
	call("wake", "read", args{"after": cursor, "until": args{"blinded": true}})
	a.settle(calm)
	a.upstream.SetResponse("смотреть", "Поле.\nВыходы: север.\n")
	timed := call("timeout", "send", args{"session_id": a.id, "command": "смотреть", "stop_on": args{"move_blocked": true}, "wait_ms": 350})
	batch, _ := timed["batch"].(args)
	token, _ := batch["reply_token"].(string)
	if len(token) != 36 || token == a.id {
		t.Fatalf("unexpected token")
	}
	call("pending", "read", args{"reply_token": token})
	a.settle(calm)
	call("matched", "read", args{"reply_token": token})
	if !slices.Equal(a.sent(), []string{"юг", "смотреть"}) {
		t.Fatal("unexpected writes")
	}
	normalizeContract(t, fixtures, a.id, token)
	data, err := json.MarshalIndent(fixtures, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "mcp-0.3.32.json")
	if os.Getenv("ARDA_RECORD_CONTRACT") == "1" {
		if err := os.WriteFile(path, append(data, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
	}
	expected, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(expected) != string(data)+"\n" {
		t.Errorf("MCP contract changed:\n%s", data)
	}
}

func normalizeContract(t *testing.T, v any, id, token string) {
	switch x := v.(type) {
	case []any:
		for _, elem := range x {
			normalizeContract(t, elem, id, token)
		}
	case args:
		for k, val := range x {
			switch k {
			case "session_id", "reply_token":
				if k == "session_id" && val != id || k == "reply_token" && val != token {
					t.Fatalf("unexpected %s", k)
				}
				x[k] = "<" + k + ">"
			case "updated_at", "last_activity_at", "received_at", "seen_at", "since":
				if _, err := time.Parse(time.RFC3339Nano, val.(string)); err != nil {
					t.Fatal(err)
				}
				x[k] = "<timestamp>"
			case "prior_ms", "before_send_ms", "await_ms", "seconds_ago":
				if val.(float64) < 0 {
					t.Fatal(k)
				}
				x[k] = 0
			default:
				normalizeContract(t, val, id, token)
			}
		}
	}
}
