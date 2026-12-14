package catalog

import "context"

// PublicationRequest is the approval submission created when a personal book
// is offered to a public library. Status is the submission's review state.
type PublicationRequest struct {
	ID     int64  `json:"id"`
	BookID int64  `json:"book_id"`
	Status string `json:"status"`
	Title  string `json:"title"`
}

// PublicationRequester hands a personal book to the publication approval
// pipeline. The catalog service never modifies the source book itself.
type PublicationRequester interface {
	RequestPublication(ctx context.Context, viewer Viewer, bookID int64) (PublicationRequest, error)
}

// CopyOutcome is the result of the copy endpoint. Status is "copied" for a new
// private copy, "exists" when the destination library already holds a book with
// the same file, "published" for an administrator's immediate publication, and
// "pending_review" for a review submission.
type CopyOutcome struct {
	Status     string              `json:"status"`
	Book       *Book               `json:"book,omitempty"`
	BookID     int64               `json:"book_id,omitempty"`
	Submission *PublicationRequest `json:"submission,omitempty"`
}

// SetPublicationRequester injects the publication approval pipeline. Without
// one, personal-book publication requests fail with a plain server error.
func (s *Service) SetPublicationRequester(requester PublicationRequester) {
	s.publicationMu.Lock()
	defer s.publicationMu.Unlock()
	s.publicationRequester = requester
}

func (s *Service) publicationRequesterForCopy() PublicationRequester {
	s.publicationMu.RLock()
	defer s.publicationMu.RUnlock()
	return s.publicationRequester
}
