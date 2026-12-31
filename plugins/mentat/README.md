# Mentat skills

Claude Code skills for projects that test their agents or services with
[Mentat](https://github.com/thetonymaster/mentat).

```text
/plugin marketplace add thetonymaster/mentat
/plugin install mentat@mentat
```

| Skill | Use it to |
| --- | --- |
| `/mentat:write-scenarios` | set Mentat up in a project and write behaviour scenarios |
| `/mentat:extend` | add a custom comparator, Gherkin phrase, driver, store or judge |
| `/mentat:maintain` | explain a red or flaky scenario, or upgrade Mentat |

To try a local change to a skill, run `claude --plugin-dir ./plugins/mentat` from the
repository root. How versions are published:
[Releasing Mentat](https://github.com/thetonymaster/mentat/blob/main/docs/releasing.md).
