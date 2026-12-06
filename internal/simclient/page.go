package simclient

import (
	"html/template"
	"net/http"
)

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Company Portal (simulated client)</title>
<style>
  body { font-family: system-ui, sans-serif; margin: 2rem; background: #fdf6e3; color: #222; }
  h1 { margin-bottom: 0; }
  .sub { color: #666; margin-top: .25rem; }
  table { border-collapse: collapse; margin-top: 1rem; width: 100%; background: #fff; }
  th, td { border: 1px solid #ccc; padding: .4rem .6rem; text-align: left; font-size: .9rem; }
  th { background: #eee8d5; }
  .active { color: #1a7f37; font-weight: 600; }
  .disabled { color: #b42318; font-weight: 600; }
  code { font-size: .8rem; }
  .bar { display: flex; gap: .5rem; align-items: center; margin-top: 1rem; }
  .warn { color: #b42318; }
</style>
</head>
<body>
<h1>Company Portal</h1>
<p class="sub">Simulated client application. This page shows this system's <strong>own</strong> account store, independent of SurfSpot. Accounts are changed only through its SCIM 2.0 API.</p>
<div class="bar">
  <button onclick="post('/admin/fail-next')" title="The next SCIM write (create/update) returns 503">Fail next write</button>
  <button onclick="if (confirm('Delete all accounts in the simulated client?')) post('/admin/reset')">Reset client</button>
  <a href="/">Refresh</a>
  {{if .PendingFailures}}<span class="warn">Next {{.PendingFailures}} SCIM write(s) will fail.</span>{{end}}
</div>
<table>
  <thead><tr><th>SCIM id</th><th>externalId</th><th>userName</th><th>Name</th><th>Email</th><th>Title</th><th>Status</th><th>Entitlements</th><th>Version</th><th>Last modified</th></tr></thead>
  <tbody>
  {{range .Users}}
    <tr>
      <td><code>{{.ID}}</code></td>
      <td><code>{{.ExternalID}}</code></td>
      <td>{{.UserName}}</td>
      <td>{{.GivenName}} {{.FamilyName}}</td>
      <td>{{.Email}}</td>
      <td>{{.Title}}</td>
      <td>{{if .Active}}<span class="active">active</span>{{else}}<span class="disabled">disabled</span>{{end}}</td>
      <td>{{range $i, $e := .Entitlements}}{{if $i}}, {{end}}{{$e}}{{else}}&mdash;{{end}}</td>
      <td>{{.Version}}</td>
      <td>{{.UpdatedAt.Format "2006-01-02 15:04:05"}}</td>
    </tr>
  {{else}}
    <tr><td colspan="10">No accounts.</td></tr>
  {{end}}
  </tbody>
</table>
<script>
  async function post(path) { await fetch(path, { method: 'POST' }); location.reload(); }
  setTimeout(() => location.reload(), 5000);
</script>
</body>
</html>`))

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.list(r.Context(), nil)
	if err != nil {
		s.log.Error("list users", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pageTmpl.Execute(w, map[string]any{"Users": users, "PendingFailures": s.pendingFailures()})
}
