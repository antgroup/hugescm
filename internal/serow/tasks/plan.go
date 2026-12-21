package tasks

// plan.go resolves a task's dependsOn graph into an ordered execution
// plan: each task waits for its dependencies, which run either in
// parallel (the default) or one after another in listed order.

import "strings"

import "fmt"

// PlanNode is one resolved task and the dependency subtrees that must
// finish before it starts. Order applies to Deps ("parallel" or
// "sequence").
type PlanNode struct {
	Task  Task
	Spec  Spec
	Order string
	Deps  []*PlanNode
}

// Walk visits the plan tree in dependency-first order.
func (p *PlanNode) Walk(fn func(*PlanNode)) {
	if p == nil || fn == nil {
		return
	}
	for _, d := range p.Deps {
		d.Walk(fn)
	}
	fn(p)
}

// BuildPlan finds label in list, resolves it and its dependsOn graph,
// and returns the execution tree. Missing dependencies, unsupported
// dependsOrder values and cycles are errors.
func BuildPlan(list []Task, label string, ctx Context) (*PlanNode, error) {
	byLabel := make(map[string]Task, len(list))
	for _, t := range list {
		byLabel[t.Label] = t
	}
	if _, ok := byLabel[label]; !ok {
		return nil, fmt.Errorf("task %q not found", label)
	}
	var build func(label string, path []string) (*PlanNode, error)
	build = func(label string, path []string) (*PlanNode, error) {
		for i, p := range path {
			if p == label {
				cycle := append(append([]string(nil), path[i:]...), label)
				return nil, fmt.Errorf("task %q: dependency cycle %s", label, joinArrow(cycle))
			}
		}
		task, ok := byLabel[label]
		if !ok {
			parent := ""
			if len(path) > 0 {
				parent = path[len(path)-1]
			}
			return nil, fmt.Errorf("task %q depends on unknown task %q", parent, label)
		}
		order, err := normalizeDependsOrder(task.DependsOrder)
		if err != nil {
			return nil, fmt.Errorf("task %q: %w", label, err)
		}
		spec, err := task.Resolve(ctx)
		if err != nil {
			return nil, err
		}
		node := &PlanNode{Task: task, Spec: spec, Order: order}
		if len(task.DependsOn) > 0 {
			path = append(path, label)
			node.Deps = make([]*PlanNode, 0, len(task.DependsOn))
			for _, dep := range task.DependsOn {
				child, err := build(dep, path)
				if err != nil {
					return nil, err
				}
				node.Deps = append(node.Deps, child)
			}
		}
		return node, nil
	}
	return build(label, nil)
}

func normalizeDependsOrder(order string) (string, error) {
	switch order {
	case "", "parallel":
		return "parallel", nil
	case "sequence":
		return "sequence", nil
	}
	return "", fmt.Errorf("unsupported dependsOrder %q", order)
}

func joinArrow(labels []string) string {
	var out strings.Builder
	for i, l := range labels {
		if i > 0 {
			out.WriteString(" -> ")
		}
		out.WriteString(l)
	}
	return out.String()
}
