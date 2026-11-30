package model

import (
	"math"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/types"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
)

// Only context-length tier conditions and homogeneous token-linear leaves
// can be split without the original request, media details, or wall clock.
func upstreamExpressionCosts(expression string, usage upstreamCostUsage) ([5]float64, error) {
	var costs [5]float64
	_, body := billingexpr.ParseExprVersion(expression)
	tree, err := parser.Parse(body)
	if err != nil {
		return costs, err
	}
	if !upstreamCostExpressionSupported(tree.Node) {
		return costs, errUnsupportedUpstreamCost
	}
	used := billingexpr.UsedVars(expression)
	var segments [4]billingexpr.TokenParams
	segments[0].P = usage.input
	segments[1].C = usage.output
	segments[2].CR = usage.read
	if !used["cr"] {
		segments[2].P = usage.read
	}
	if used["cc"] {
		segments[3].CC = usage.write
	} else {
		segments[3].P = usage.write
	}
	if used["cc1h"] {
		segments[3].CC1h = usage.write1h
	} else if used["cc"] {
		segments[3].CC += usage.write1h * types.ClaudeCacheCreation1hMultiplier
	} else {
		segments[3].P += usage.write1h * types.ClaudeCacheCreation1hMultiplier
	}
	if used["cc12h"] {
		segments[3].CC12h = usage.write12h
	} else if used["cc"] {
		segments[3].CC += usage.write12h * types.OpenAICacheCreation12hMultiplier
	} else {
		segments[3].P += usage.write12h * types.OpenAICacheCreation12hMultiplier
	}
	full := billingexpr.TokenParams{P: usage.inputLen, C: usage.output, Len: usage.inputLen, CR: usage.read, CC: usage.write}
	if !usage.inputInclusive {
		full.P = usage.input
	}
	if used["cr"] {
		if usage.inputInclusive {
			full.P -= usage.read
		}
	} else if !usage.inputInclusive {
		full.P += usage.read
	}
	ccTokens := usage.write
	for _, ttl := range []struct {
		name              string
		count, multiplier float64
		field             *float64
	}{{"cc1h", usage.write1h, types.ClaudeCacheCreation1hMultiplier, &full.CC1h}, {"cc12h", usage.write12h, types.OpenAICacheCreation12hMultiplier, &full.CC12h}} {
		if used[ttl.name] {
			*ttl.field = ttl.count
			if usage.inputInclusive {
				full.P -= ttl.count
			}
		} else {
			ccTokens += ttl.count
			full.CC += ttl.count * ttl.multiplier
		}
	}
	if used["cc"] {
		if usage.inputInclusive {
			full.P -= ccTokens
		}
	} else {
		if usage.inputInclusive {
			full.P += full.CC - ccTokens
		} else {
			full.P += full.CC
		}
		full.CC = 0
	}
	full.P = math.Max(full.P, 0)
	for i := range segments {
		segments[i].Len = usage.inputLen
	}
	total, trace, err := billingexpr.RunExpr(expression, full)
	if err != nil {
		return costs, err
	}
	if total < 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return costs, errUnsupportedUpstreamCost
	}
	if trace.BillingUnit == billingexpr.BillingUnitRequest {
		costs[4] = total
		return costs, nil
	}
	sum := float64(0)
	for i, segment := range segments {
		cost, partTrace, err := billingexpr.RunExpr(expression, segment)
		if err != nil {
			return costs, err
		}
		if cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) || partTrace.MatchedTier != trace.MatchedTier || partTrace.BillingUnit != trace.BillingUnit {
			return costs, errUnsupportedUpstreamCost
		}
		costs[i] = cost
		sum += cost
	}
	if math.Abs(sum-total) > 1e-9*math.Max(1, math.Abs(total)) {
		return costs, errUnsupportedUpstreamCost
	}
	return costs, nil
}

func upstreamCostExpressionSupported(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.ConditionalNode:
		return upstreamCostLenCondition(n.Cond) && upstreamCostExpressionSupported(n.Exp1) && upstreamCostExpressionSupported(n.Exp2)
	case *ast.CallNode:
		callee, ok := n.Callee.(*ast.IdentifierNode)
		if !ok || callee.Value != "tier" || len(n.Arguments) != 2 {
			return false
		}
		if _, ok := n.Arguments[0].(*ast.StringNode); !ok {
			return false
		}
		if fixed, ok := n.Arguments[1].(*ast.CallNode); ok {
			name, ok := fixed.Callee.(*ast.IdentifierNode)
			if ok && name.Value == "fixed" && len(fixed.Arguments) == 1 {
				form, ok := upstreamCostLinearForm(fixed.Arguments[0])
				return ok && form.isConstant() && form.constant >= 0
			}
		}
		return upstreamCostExpressionSupported(n.Arguments[1])
	default:
		form, ok := upstreamCostLinearForm(node)
		if !ok || form.constant != 0 {
			return false
		}
		for _, coefficient := range form.coefficients {
			if coefficient < 0 || math.IsNaN(coefficient) || math.IsInf(coefficient, 0) {
				return false
			}
		}
		return true
	}
}

func upstreamCostLenCondition(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.BoolNode:
		return true
	case *ast.UnaryNode:
		return n.Operator == "!" && upstreamCostLenCondition(n.Node)
	case *ast.BinaryNode:
		switch n.Operator {
		case "&&", "||", "and", "or":
			return upstreamCostLenCondition(n.Left) && upstreamCostLenCondition(n.Right)
		case "<", "<=", ">", ">=", "==", "!=":
			return upstreamCostLenOperand(n.Left) && upstreamCostLenOperand(n.Right)
		}
	}
	return false
}

func upstreamCostLenOperand(node ast.Node) bool {
	if identifier, ok := node.(*ast.IdentifierNode); ok {
		return identifier.Value == "len"
	}
	form, ok := upstreamCostLinearForm(node)
	return ok && form.isConstant() && !math.IsNaN(form.constant) && !math.IsInf(form.constant, 0)
}

type upstreamCostLinear struct {
	constant     float64
	coefficients [6]float64
}

func (form upstreamCostLinear) isConstant() bool {
	for _, coefficient := range form.coefficients {
		if coefficient != 0 {
			return false
		}
	}
	return true
}

// Static affine analysis excludes nonlinear expressions even when a particular
// request's zero token dimensions would make numerical probes appear linear.
func upstreamCostLinearForm(node ast.Node) (upstreamCostLinear, bool) {
	var result upstreamCostLinear
	switch n := node.(type) {
	case *ast.IntegerNode:
		result.constant = float64(n.Value)
		return result, true
	case *ast.FloatNode:
		result.constant = n.Value
		return result, true
	case *ast.IdentifierNode:
		for i, name := range []string{"p", "c", "cr", "cc", "cc1h", "cc12h"} {
			if n.Value == name {
				result.coefficients[i] = 1
				return result, true
			}
		}
	case *ast.UnaryNode:
		child, ok := upstreamCostLinearForm(n.Node)
		if !ok {
			return result, false
		}
		switch n.Operator {
		case "+":
			return child, true
		case "-":
			child.constant = -child.constant
			for i := range child.coefficients {
				child.coefficients[i] = -child.coefficients[i]
			}
			return child, true
		}
	case *ast.BinaryNode:
		left, lok := upstreamCostLinearForm(n.Left)
		right, rok := upstreamCostLinearForm(n.Right)
		if !lok || !rok {
			return result, false
		}
		switch n.Operator {
		case "+", "-":
			factor := float64(1)
			if n.Operator == "-" {
				factor = -1
			}
			left.constant += factor * right.constant
			for i := range left.coefficients {
				left.coefficients[i] += factor * right.coefficients[i]
			}
			return left, true
		case "*", "/":
			if n.Operator == "*" && !right.isConstant() {
				left, right = right, left
			}
			if !right.isConstant() {
				return result, false
			}
			factor := right.constant
			if n.Operator == "/" {
				if factor == 0 {
					return result, false
				}
				factor = 1 / factor
			}
			left.constant *= factor
			for i := range left.coefficients {
				left.coefficients[i] *= factor
			}
			return left, true
		}
	}
	return result, false
}
