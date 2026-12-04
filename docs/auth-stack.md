# Auth stack: session, user and CSRF

The three packages split the work: `session` owns the cookie and finds the row, `user` turns the row into your user type and gates routes, and `middleware.CSRF` protects the forms.

```go
type Context struct {
	router.Base
	Store *store.Queries
}

var sessions = session.New[*Context](session.Config[store.Session]{
	Find: func(ctx context.Context, hash []byte) (store.Session, error) {
		c := ctx.(*Context)
		s, err := c.Store.SessionByHash(c, hash) // ... WHERE token_hash = $1 AND expires_at > now()
		if errors.Is(err, sql.ErrNoRows) {
			return s, session.ErrNotFound
		}
		return s, err
	},
	// Rolling expiry: move the row forward at most every hour, and the cookie with it.
	Roll: func(ctx context.Context, s store.Session) (time.Time, error) {
		if time.Until(s.ExpiresAt) > 29*24*time.Hour {
			return time.Time{}, nil
		}
		c := ctx.(*Context)
		return c.Store.ExtendSession(c, s.ID, time.Now().Add(30*24*time.Hour))
	},
})

var users = user.New(func(c *Context) (store.User, error) {
	s, ok := sessions.From(c)
	if !ok {
		return store.User{}, user.ErrUnknown
	}
	return c.Store.UserByID(c, s.UserID)
})

func routes(r *router.Router[*Context]) {
	r.Use(
		middleware.RealIPWithConfig(/* see behind-a-proxy.md */),
		middleware.AssumeHTTPS[*Context],
		middleware.RequestID[*Context],
		middleware.Logger[*Context],
		middleware.Recover[*Context],
		sessions.Middleware(),
		users.Middleware(),
		middleware.CSRF[*Context],
	)

	r.GET("/login", showLogin)       // CSRFTokenFrom(c) in the form
	r.POST("/login", login)
	r.POST("/logout", logout)

	r.Group(func(r *router.Router[*Context]) {
		r.Use(users.Require(user.RequireConfig{LoginURL: "/login"}))
		r.GET("/dashboard", dashboard)
	})
}

func login(c *Context) error {
	// ... check the credentials, then:
	tok := session.NewToken()
	row, err := c.Store.CreateSession(c, account.ID, tok.Hash, time.Now().Add(30*24*time.Hour))
	if err != nil {
		return err
	}
	if err := sessions.Start(c, tok, row, row.ExpiresAt); err != nil {
		return err
	}
	next := cmp.Or(c.Query(user.DefaultNextParam), "/dashboard")
	return c.LocalRedirect(http.StatusSeeOther, next)
}

func logout(c *Context) error {
	if row, ok := sessions.From(c); ok {
		if err := c.Store.DeleteSession(c, row.ID); err != nil {
			return err
		}
	}
	if err := sessions.End(c); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/")
}
```

Notes:

- **Only the hash** of a token reaches the database; a copy of the table opens no session.
- **Each sign-in is a new token and a new row**, so there is nothing to rotate against session fixation.
- **Sign out everywhere** by deleting the user's rows: the next request of each device finds nothing and clears its cookie.
- **CSRF**: browsers that send `Sec-Fetch-Site` pass same-origin requests without a token; the token covers the rest. Render `middleware.CSRFTokenFrom(c)` into each form.
- **HTTPS** is what gives both cookies their `__Host-` names. See [the production checklist](production.md).
