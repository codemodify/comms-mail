package mailwords

import (
	"fmt"
	"strings"

	"github.com/codemodify/comms-mail/mailcore"
)

// Filters' words: the tests and actions a rule offers, and a rule in a
// line, as Settings › Filters says them in the window, the terminal and
// the web page.

// Choice is one of a list's choices: its key in the rule, its words.
type Choice struct{ Key, Label string }

// RuleFields are the fields a test reads, RuleOps how it compares,
// RuleActions what a rule does; EditorFields and EditorActions are what
// the rule editor offers.
var RuleFields = []Choice{
	{"from", "From"}, {"to", "To or Cc"}, {"subject", "Subject"}, {"body", "Body"},
}

var RuleOps = []Choice{
	{"contains", "contains"}, {"notcontains", "doesn't contain"}, {"is", "is"},
	{"isnot", "isn't"}, {"begins", "begins with"}, {"ends", "ends with"},
}

var RuleActions = []Choice{
	{"move", "Move to folder"}, {"tag", "Tag"}, {"markRead", "Mark read"}, {"star", "Star"}, {"delete", "Delete"},
}

// LabelOf is key's words in list, the key itself when list lacks it.
func LabelOf(list []Choice, key string) string {
	for _, x := range list {
		if strings.EqualFold(x.Key, key) {
			return x.Label
		}
	}
	return key
}

// RuleSummary says what a rule does in a line.
func RuleSummary(r mailcore.FilterRule, folderName func(mailcore.FolderID) string) string {
	var tests []string
	where := ""
	for _, c := range r.Conditions {
		switch strings.ToLower(c.Field) {
		case "account":
			where = " (" + c.Value
		case "inbox":
			if where == "" {
				where = " (Inbox"
			} else {
				where += " Inbox"
			}
		case "attachment":
			tests = append(tests, "has an attachment")
		case "unread":
			tests = append(tests, "is unread")
		case "tag":
			tests = append(tests, "is tagged "+c.Value)
		case "header":
			tests = append(tests, fmt.Sprintf("%s %s “%s”", c.Header, LabelOf(RuleOps, OrDefault(c.Op, "contains")), c.Value))
		default:
			tests = append(tests, fmt.Sprintf("%s %s “%s”", LabelOf(RuleFields, c.Field), LabelOf(RuleOps, OrDefault(c.Op, "contains")), c.Value))
		}
	}
	if where != "" {
		where += ")"
	}
	join := " and "
	if r.Any {
		join = " or "
	}
	var acts []string
	for _, a := range r.Actions {
		switch strings.ToLower(a.Type) {
		case "move":
			dest := a.Path
			if a.Folder != "" {
				dest = folderName(a.Folder)
			}
			acts = append(acts, "move to "+dest)
		case "tag":
			acts = append(acts, "tag "+a.Tag)
		case "stop":
			acts = append(acts, "stop")
		default:
			acts = append(acts, strings.ToLower(LabelOf(RuleActions, a.Type)))
		}
	}
	return "When " + strings.Join(tests, join) + where + ": " + strings.Join(acts, ", ")
}

// OrDefault is s, or def when s is blank.
func OrDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// EditableRule reports whether the editor can show r whole: every test
// and action is one it offers (an account or Inbox scope is kept as it is).
func EditableRule(r mailcore.FilterRule) bool {
	for _, c := range r.Conditions {
		switch strings.ToLower(c.Field) {
		case "account", "inbox", "from", "to", "subject", "body", "tag", "attachment", "unread":
		default:
			return false
		}
	}
	for _, a := range r.Actions {
		switch strings.ToLower(a.Type) {
		case "move", "tag", "markread", "read", "markunread", "unread", "star", "flag", "delete", "stop":
		default:
			return false
		}
	}
	return true
}

// Tests and actions the editor offers, beyond ruleFields / ruleActions.
var EditorFields = []Choice{
	{"from", "From"}, {"to", "To or Cc"}, {"subject", "Subject"}, {"body", "Body"},
	{"header", "Header"}, {"tag", "Tagged"}, {"attachment", "Has an attachment"}, {"unread", "Is unread"},
}

var EditorActions = []Choice{
	{"move", "Move to folder"}, {"tag", "Tag"}, {"markRead", "Mark read"},
	{"markUnread", "Mark unread"}, {"star", "Star"}, {"delete", "Delete"},
}

// KeyIndex is key's place in list (older spellings too), 0 when missing.
func KeyIndex(list []Choice, key string) int {
	for i, x := range list {
		if strings.EqualFold(x.Key, key) {
			return i
		}
	}
	switch strings.ToLower(key) { // older spellings
	case "read":
		return KeyIndex(list, "markRead")
	case "unread":
		return KeyIndex(list, "markUnread")
	case "flag":
		return KeyIndex(list, "star")
	}
	return 0
}

// LabelsOf are list's words.
func LabelsOf(list []Choice) []string {
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = x.Label
	}
	return out
}

// RuleTest is one of the editor's tests: its field (EditorFields' key),
// how it compares (RuleOps' key), the text, and for a Header test the
// header.
type RuleTest struct{ Field, Op, Value, Header string }

// RuleDo is one of the editor's actions: its type (EditorActions' key),
// and the folder (or a folder not synced yet, by server path and account)
// or the tag.
type RuleDo struct {
	Type          string
	Folder        mailcore.FolderID
	Path, Account string
	Tag           string
}

// BuildRule is the rule the editor holds, as the window's Save makes it:
// base's ID and its account scope kept, the tests (all, or any), the
// actions, Inbox only, Stop, On; named after its first test when no name
// is given. The error says what is missing, in the window's words.
func BuildRule(base mailcore.FilterRule, name string, any, inboxOnly, stop, on bool, tests []RuleTest, acts []RuleDo) (mailcore.FilterRule, error) {
	out := base
	out.Any = any
	out.Enabled, out.Stop = on, stop
	out.Conditions = nil
	for _, c := range base.Conditions {
		if strings.EqualFold(c.Field, "account") {
			out.Conditions = append(out.Conditions, c)
		}
	}
	if inboxOnly {
		out.Conditions = append(out.Conditions, mailcore.RuleCondition{Field: "inbox"})
	}
	if len(tests) == 0 {
		return out, fmt.Errorf("a rule needs a test")
	}
	var first string
	for _, t := range tests {
		label := LabelOf(EditorFields, t.Field)
		c := mailcore.RuleCondition{Field: t.Field}
		switch t.Field {
		case "attachment", "unread":
		case "tag":
			c.Value = strings.TrimSpace(t.Value)
			if c.Value == "" {
				return out, fmt.Errorf("say which tag")
			}
		case "header":
			c.Header = strings.TrimSpace(t.Header)
			if c.Header == "" {
				return out, fmt.Errorf("say which header (List-Id, X-Spam-Flag, …)")
			}
			c.Op, c.Value = OrDefault(t.Op, "contains"), strings.TrimSpace(t.Value)
		default:
			c.Op, c.Value = OrDefault(t.Op, "contains"), strings.TrimSpace(t.Value)
			if c.Value == "" {
				return out, fmt.Errorf("say what %s should %s", strings.ToLower(label), LabelOf(RuleOps, c.Op))
			}
		}
		if first == "" {
			first = strings.TrimSpace(label + " " + LabelOf(RuleOps, c.Op) + " " + c.Value)
		}
		out.Conditions = append(out.Conditions, c)
	}
	if len(acts) == 0 {
		return out, fmt.Errorf("a rule needs an action")
	}
	out.Actions = nil
	for _, d := range acts {
		a := mailcore.RuleAction{Type: d.Type}
		switch d.Type {
		case "move":
			switch {
			case d.Folder != "":
				a.Folder = d.Folder
			case d.Path != "":
				a.Path, a.Account = d.Path, d.Account
			default:
				return out, fmt.Errorf("choose the folder to move to")
			}
		case "tag":
			if strings.TrimSpace(d.Tag) == "" {
				return out, fmt.Errorf("choose the tag")
			}
			a.Tag = d.Tag
		}
		out.Actions = append(out.Actions, a)
	}
	if out.Stop {
		out.Actions = append(out.Actions, mailcore.RuleAction{Type: "stop"})
	}
	out.Name = strings.TrimSpace(name)
	if out.Name == "" {
		out.Name = first
	}
	return out, nil
}

// RuleTests and RuleDos are a rule's tests and actions as the editor
// shows them (the account scope, Inbox only and Stop left to the rule).
func RuleTests(r mailcore.FilterRule) (tests []RuleTest, inboxOnly bool) {
	for _, c := range r.Conditions {
		switch strings.ToLower(c.Field) {
		case "inbox":
			inboxOnly = true
		case "account":
		default:
			tests = append(tests, RuleTest{Field: EditorFields[KeyIndex(EditorFields, c.Field)].Key, Op: OrDefault(c.Op, "contains"), Value: c.Value, Header: c.Header})
		}
	}
	return tests, inboxOnly
}

// RuleDos are r's actions but Stop, and whether it stops.
func RuleDos(r mailcore.FilterRule) (acts []RuleDo, stop bool) {
	stop = r.Stop
	for _, a := range r.Actions {
		if strings.EqualFold(a.Type, "stop") {
			stop = true
			continue
		}
		acts = append(acts, RuleDo{Type: EditorActions[KeyIndex(EditorActions, a.Type)].Key, Folder: a.Folder, Path: a.Path, Account: a.Account, Tag: a.Tag})
	}
	return acts, stop
}
