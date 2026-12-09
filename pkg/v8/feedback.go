package v8

// Feedback vectors as --log-feedback-vector prints them (FeedbackVector::
// FeedbackVectorPrint, V8 12.4), and which operand of an instruction names its
// feedback slot.

import (
	"regexp"
	"strconv"
	"strings"
)

// Slot is one slot of a printed feedback vector.
type Slot struct {
	Slot  int
	Kind  string   // BinaryOp, CompareOp, LoadProperty, Call, JumpLoop, ...
	State string   // BinaryOp:Number, MONOMORPHIC, UNINITIALIZED, ...
	Maps  []uint64 // the maps the slot's text names, in order, once each
	Text  string   // the slot as printed
}

var (
	reSlot    = regexp.MustCompile(`^ - slot #(\d+) (\S+)(?: (.*?))?(?: \{)?$`)
	reSlotMap = regexp.MustCompile(`(0x[0-9a-f]+) <Map`)
)

// ParseSlots reads the slot lines of a printed vector.
func ParseSlots(printed string) []Slot {
	var out []Slot
	lines := strings.Split(printed, "\n")
	for i := 0; i < len(lines); i++ {
		m := reSlot.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		s := Slot{Slot: n, Kind: m[2], State: strings.TrimSuffix(strings.TrimSpace(m[3]), " {")}
		text := []string{lines[i]}
		for i+1 < len(lines) && !strings.HasPrefix(lines[i+1], " - ") {
			i++
			text = append(text, lines[i])
		}
		s.Text = strings.Join(text, "\n")
		seen := map[uint64]bool{}
		for _, mm := range reSlotMap.FindAllStringSubmatch(s.Text, -1) {
			a, _ := addr(mm[1])
			if a != 0 && !seen[a] {
				seen[a] = true
				s.Maps = append(s.Maps, a)
			}
		}
		out = append(out, s)
	}
	return out
}

// slotOperand gives, for each bytecode that has a feedback slot, the position
// of that slot among the operands as the listing prints them. Positions are of
// printed operands: a register list prints as one "r1-r3" and its count is not
// printed (BytecodeDecoder::Decode). From V8 12.4's bytecodes.h and the
// bytecode generator; the slot is the Idx operand the bytecode's handler reads
// as a feedback slot. GetIterator has a second slot (the call) after the first.
var slotOperand = map[string]int{
	"Add": 1, "Sub": 1, "Mul": 1, "Div": 1, "Mod": 1, "Exp": 1,
	"BitwiseOr": 1, "BitwiseXor": 1, "BitwiseAnd": 1, "ShiftLeft": 1, "ShiftRight": 1, "ShiftRightLogical": 1,
	"AddSmi": 1, "SubSmi": 1, "MulSmi": 1, "DivSmi": 1, "ModSmi": 1, "ExpSmi": 1,
	"BitwiseOrSmi": 1, "BitwiseXorSmi": 1, "BitwiseAndSmi": 1, "ShiftLeftSmi": 1, "ShiftRightSmi": 1, "ShiftRightLogicalSmi": 1,
	"Inc": 0, "Dec": 0, "Negate": 0, "BitwiseNot": 0, "ToNumber": 0, "ToNumeric": 0,
	"TestEqual": 1, "TestEqualStrict": 1, "TestLessThan": 1, "TestGreaterThan": 1, "TestLessThanOrEqual": 1,
	"TestGreaterThanOrEqual": 1, "TestInstanceOf": 1, "TestIn": 1,
	"LdaGlobal": 1, "LdaGlobalInsideTypeof": 1, "StaGlobal": 1, "LdaLookupGlobalSlot": 1, "LdaLookupGlobalSlotInsideTypeof": 1,
	"GetNamedProperty": 2, "GetNamedPropertyFromSuper": 2, "SetNamedProperty": 2, "DefineNamedOwnProperty": 2,
	"GetKeyedProperty": 1, "GetEnumeratedKeyedProperty": 3, "SetKeyedProperty": 2, "StaInArrayLiteral": 2,
	"DefineKeyedOwnProperty": 3, "DefineKeyedOwnPropertyInLiteral": 3,
	"CallAnyReceiver": 2, "CallProperty": 2, "CallUndefinedReceiver": 2, "CallWithSpread": 2, "Construct": 2, "ConstructWithSpread": 2,
	"CallProperty0": 2, "CallProperty1": 3, "CallProperty2": 4,
	"CallUndefinedReceiver0": 1, "CallUndefinedReceiver1": 2, "CallUndefinedReceiver2": 3, "ConstructForwardAllArgs": 1,
	"CreateRegExpLiteral": 1, "CreateArrayLiteral": 1, "CreateObjectLiteral": 1, "GetTemplateObject": 1,
	"CreateEmptyArrayLiteral": 0, "CloneObject": 2, "JumpLoop": 2, "ForInPrepare": 1, "ForInNext": 3, "GetIterator": 1,
}

// opcodeAndOperands splits an instruction's text: "GetNamedProperty a0, [0], [1]"
// → "GetNamedProperty", ["a0", "[0]", "[1]"]. A jump's trailing target
// "(0x… @ 29)" is dropped; Wide and ExtraWide prefixes print as ".Wide" suffixes
// on the opcode in V8 12.4 and are kept on the opcode.
func opcodeAndOperands(text string) (string, []string) {
	op, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	if i := strings.Index(rest, " (0x"); i >= 0 {
		rest = rest[:i]
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return op, nil
	}
	return op, strings.Split(rest, ", ")
}

// SlotOf is the feedback slot an instruction reads, or -1.
func SlotOf(text string) int {
	op, operands := opcodeAndOperands(text)
	op = strings.TrimSuffix(strings.TrimSuffix(op, ".Wide"), ".ExtraWide")
	at, ok := slotOperand[op]
	if !ok || at >= len(operands) {
		return -1
	}
	s := operands[at]
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return -1
	}
	n, err := strconv.Atoi(s[1 : len(s)-1])
	if err != nil {
		return -1
	}
	return n
}
