package model

// Stack is a chain of open pull requests in one repository, each based on the head branch of the one below.
type Stack struct {
	ID     int64
	RepoID int64
	// Members run from the Bottom of the stack (position 1) up.
	Members []PullRequest
}

// StackPlace is a pull request's position in its Stack, 1 being the Bottom, and the numbers of all its members.
type StackPlace struct {
	Position int
	Numbers  []int
}

// Top is the member with no Child.
func (s *Stack) Top() *PullRequest {
	return &s.Members[len(s.Members)-1]
}

// Index is the position in Members of the pull request with id, or -1.
func (s *Stack) Index(pullID int64) int {
	for i := range s.Members {
		if s.Members[i].ID == pullID {
			return i
		}
	}
	return -1
}
