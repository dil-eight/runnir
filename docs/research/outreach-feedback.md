# Outreach Feedback

Reactions to the message that introduced Runnir, collected by hand. Nobody had the app in hand: these are answers to a pitch, relayed second-hand, not usage feedback. Three answers are too few to say anything about the market; they are kept so that patterns can show once more arrive.

## 2026-12-05: three answers relayed from one contact

| # | Answer (translated) | Reading | Decision |
| --- | --- | --- | --- |
| 1 | "Funny, a year or two ago it would have been useful. Now every developer works AI-first: the neural network deploys projects, and when the pipeline fails it reads the logs and fixes them itself. So such an app is not really needed." | The one real objection, and it is about value. It treats Runnir as a way to debug a failed pipeline after the push. The loop an agent runs, push, wait for CI, read the log, fix, is the one Runnir shortens: a local run (act) shows the failure before the push and spends no Actions minutes, and the MCP server lets the agent start that run and read the job log itself | Put the speed of the check before the push, and "for you and for your AI agent", first in the pitch. The README already names MCP for AI agents; the first message did not |
| 2 | "Hi. Not my thing. I don't use GitHub." | Not the audience: Runnir works with GitHub Actions only | Choose recipients who run GitHub Actions before writing to them |
| 3 | "Well, if it speeds up testing and so on, cool." | Interest on one condition, and the condition is speed of feedback, not a nicer view of runs | Same as 1: lead with the shortened loop |

## Open questions

- Does a developer who already works with an agent see the local run and MCP as something they lack, or does the agent's own CI loop feel good enough? Only someone who has tried a local run can answer.
- Which message text did these three answer? It is not recorded here; keep the text next to the answers from the next round.
