package api

import (
	"io"
	"net/http"

	"github.com/skulls562/colmena/internal/loan"
	"github.com/skulls562/colmena/internal/store"
)

// Prestar un servidor a otra persona (docs/API.md, «Prestar un servidor»). El trabajo está en internal/loan. Todo lo hace la
// dueña del servidor: con quien se comparte solo ve que está prestado, no a quién ni qué llegó.

func (s *Server) getLoansSetting(w http.ResponseWriter, r *http.Request) error {
	s.writeJSON(w, http.StatusOK, map[string]bool{"on": s.Loans.On()})
	return nil
}

func (s *Server) putLoansSetting(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		On *bool `json:"on"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.On == nil {
		return badRequest("on", "es obligatorio")
	}
	err := s.Loans.SetOn(r.Context(), *in.On)
	detail := "off"
	if *in.On {
		detail = "on"
	}
	s.audited(r, "settings.loans", "", detail, err)
	if err != nil {
		return err
	}
	return s.getLoansSetting(w, r)
}

type friendsView struct {
	Me      loan.Me       `json:"me"`
	Friends []loan.Person `json:"friends"`
}

func (s *Server) listFriends(w http.ResponseWriter, r *http.Request) error {
	if !s.Loans.On() {
		return loan.ErrOff
	}
	user := currentUser(r).ID
	me, err := s.Loans.Me(r.Context(), user)
	if err != nil {
		return err
	}
	list, err := s.Loans.Friends(r.Context(), user)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, friendsView{me, list})
	return nil
}

func (s *Server) addFriend(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
		Code string `json:"code"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	f, err := s.Loans.AddFriend(r.Context(), currentUser(r).ID, in.Name, in.Code)
	s.audited(r, "friend.add", "", f.ID, err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusCreated, f)
	return nil
}

func (s *Server) removeFriend(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("friend")
	err := s.Loans.RemoveFriend(r.Context(), currentUser(r).ID, id)
	s.audited(r, "friend.remove", "", shorten(id), err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listLoans(w http.ResponseWriter, r *http.Request) error {
	user := currentUser(r)
	servers := map[string]loan.Status{}
	for _, id := range s.Loans.IDs() {
		if s.sees(user, id, store.CapView) {
			servers[id] = s.Loans.Status(id, user.Owns(id))
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"on": s.Loans.On(), "servers": servers})
	return nil
}

func (s *Server) getLoan(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	s.writeJSON(w, http.StatusOK, s.Loans.Status(id, currentUser(r).Owns(id)))
	return nil
}

func (s *Server) lendServer(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Friend string `json:"friend"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	t, err := s.Loans.Lend(r.Context(), r.PathValue("id"), in.Friend, currentUser(r).Username)
	return s.accepted(w, r, "loan.lend.begin", shorten(in.Friend), t, err)
}

func (s *Server) returnServer(w http.ResponseWriter, r *http.Request) error {
	t, err := s.Loans.Return(r.PathValue("id"), currentUser(r).Username)
	return s.accepted(w, r, "loan.return.begin", "", t, err)
}

func (s *Server) recoverServer(w http.ResponseWriter, r *http.Request) error {
	t, err := s.Loans.Recover(r.PathValue("id"), currentUser(r).Username)
	return s.accepted(w, r, "loan.recover.begin", "", t, err)
}

func (s *Server) downloadLoan(w http.ResponseWriter, r *http.Request) error {
	if r.Method == http.MethodGet {
		if err := s.limitTransfers(w, r); err != nil {
			return err
		}
	}
	id := r.PathValue("id")
	out, err := s.Loans.Parcel(id)
	if err != nil {
		return err
	}
	defer out.Close()
	attach(w, out.Name)
	if r.Method != http.MethodGet {
		return nil
	}
	err = out.Write(r.Context(), &steadyWriter{ResponseWriter: w, rc: http.NewResponseController(w)})
	s.audited(r, "loan.download", id, "", err)
	if err != nil {
		s.Log.Warn("descarga de un préstamo cortada", "instance", id, "error", err)
		panic(http.ErrAbortHandler) // ya se envió una parte: que el navegador vea que está incompleta
	}
	return nil
}

func (s *Server) receiveLoan(w http.ResponseWriter, r *http.Request) error {
	refuse := func(err error) error {
		discardBody(w, r, s.MaxUpload+maxBody)
		return err
	}
	if err := s.limitTransfers(w, r); err != nil {
		return refuse(err)
	}
	if r.ContentLength > s.MaxUpload+maxBody {
		w.Header().Set("Connection", "close")
		return s.uploadTooLarge()
	}
	in, err := s.Backups.ReceiveServer()
	if err != nil {
		return refuse(err)
	}
	defer in.Close()
	if err := s.eachPart(w, r, s.MaxUpload+maxBody, func(_ string, part io.Reader) error { return in.Add(r.Context(), part, s.MaxUpload) }); err != nil {
		return err
	}
	out, err := s.Loans.Receive(r.Context(), in, currentUser(r), r.URL.Query().Get("accept") == "true")
	s.audited(r, "loan.receive.begin", out.Instance, "", err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusAccepted, out)
	return nil
}

// maxReview da para aprobar de una vez los miles de mods de un servidor grande.
const maxReview = 2 << 20

func (s *Server) reviewLoan(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Approve []loan.Approval `json:"approve"`
	}
	if err := readJSONLimit(w, r, &in, maxReview); err != nil {
		return err
	}
	if in.Approve == nil {
		return badRequest("approve", "es obligatorio; vacío no aprueba nada")
	}
	id := r.PathValue("id")
	err := s.Loans.Decide(r.Context(), id, in.Approve)
	s.audited(r, "loan.review", id, "", err)
	if err != nil {
		return err
	}
	return s.getLoan(w, r)
}
