// Package pipeline is the model of the Pipeline page: facts in, boards out,
// no I/O.
//
// The idea in plain words: the owner wants to see, per project, where each
// piece of work is, the way an architecture diagram shows boxes and arrows.
// A piece of work is a branch an agent sits on, or an open pull request, in
// one project. Each one is put in the step (a block) that a fact Arbor can
// observe says it is in: an agent on a branch with no open pull request is
// "working", a draft pull request is "draft", an open pull request that is not
// a draft is "ready for review", and any of them whose agent asks the owner
// something is on the "needs you" side path. Nothing here guesses a verdict
// ("stuck"); a link between a branch and a pull request made by the branch's
// name is marked as a guess.
//
// The steps and the arrows between them are a Graph, so a later slice can
// bring its own steps (an agent saying which step it is in) without changing
// the drawing in internal/ui. The app (internal/app/pipeline.go) gathers the
// facts; internal/ui/pipeline_pane.go draws a Board.
package pipeline
