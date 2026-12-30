# Example workspace

One file per use case. Once the engine exists these run as-is:

    firegate validate
    firegate run --env staging --tags smoke,contract
    firegate run suites/02-crud-flow.yaml --env local --report junit,html
    firegate ui

Secrets come from the environment (TEST_EMAIL, TEST_PASSWORD,
CLIENT_ID, CLIENT_SECRET) or a local gitignored .env file.
