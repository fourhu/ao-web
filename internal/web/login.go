package web

import "net/http"

const loginPageHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Orchestrator Web Login</title>
</head>
<body>
  <main>
    <h1>Orchestrator Web</h1>
    <p>Enter the temporary local web token to continue.</p>
    <form method="post" action="/auth/login">
      <label for="token">Web token</label>
      <input id="token" name="token" type="password" autocomplete="current-password" required>
      <button type="submit">Log in</button>
    </form>
  </main>
</body>
</html>
`

func serveLoginPage(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// With no-referrer, browsers send Origin: null on the form POST.
	// Keep the origin for same-origin login without leaking it cross-site.
	w.Header().Set("Referrer-Policy", "same-origin")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return true
	}
	_, _ = w.Write([]byte(loginPageHTML))
	return true
}
