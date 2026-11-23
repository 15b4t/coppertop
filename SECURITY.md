# Security

Please report vulnerabilities privately using GitHub's "Report a vulnerability" button on the repository's
Security tab, not in a public issue.

This is a hobby-scale project with no support commitment. It is meant for local use: the default dev API key
and database credentials in `.env.example` and `docker-compose.yml` are not secure, there is no CSRF
protection, and the deployment is single-instance. Do not expose it to the internet as it stands.

If the AI assistant is enabled, board data is sent to the configured LLM provider. Keep the provider key in
`backend/.env`, never in the frontend or in version control.
