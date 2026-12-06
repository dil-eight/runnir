# Outreach Feedback

Reactions to the message that introduced Runnir, collected by hand. Nobody had the app in hand: these are answers to a pitch, relayed second-hand, not usage feedback. Three answers are too few to say anything about the market; they are kept so that patterns can show once more arrive.

## 2026-12-05: three answers relayed from one contact

| # | Answer (translated) | Reading | Decision |
| --- | --- | --- | --- |
| 1 | "Funny, a year or two ago it would have been useful. Now every developer works AI-first: the neural network deploys projects, and when the pipeline fails it reads the logs and fixes them itself. So such an app is not really needed." | The one real objection, and it is about value. It treats Runnir as a way to debug a failed pipeline after the push. The loop an agent runs, push, wait for CI, read the log, fix, is the one Runnir shortens: a local run (act) shows the failure before the push and spends no Actions minutes, and the MCP server lets the agent start that run and read the job log itself | Put the speed of the check before the push, and "for you and for your AI agent", first in the pitch. The README already names MCP for AI agents; the first message did not |
| 2 | "Hi. Not my thing. I don't use GitHub." | Not the audience: Runnir works with GitHub Actions only | Choose recipients who run GitHub Actions before writing to them |
| 3 | "Well, if it speeds up testing and so on, cool." | Interest on one condition, and the condition is speed of feedback, not a nicer view of runs | Same as 1: lead with the shortened loop |

## Who to write to

Checked against the [pain research](github-actions/pain-points.md) (49 evidence rows from public threads, up to 2026-11-30) to see whether the three answers came from the audience at all.

- **Who the research shows.** People who work through GitHub Actions by hand right now and say so in public: 27 of the 49 rows are GitHub Discussions, 7 are issues in `nektos/act` and `actions/runner`, 5 are r/devops. The rest are Hacker News, Stack Overflow and r/github.
- **What hurts most.** Checking a workflow before the push (P05): six authors, four of them in `nektos/act` issues, the others in r/devops and on Hacker News; they test workflow changes on `main` because a local run does not match GitHub. Then manual dispatch (P01, three authors), re-running a failed job (P03, two) and finding a run (P04, one). Runs stuck in queued (P09, seven authors) is the largest group, but it is a GitHub-side fault that Runnir does not fix.
- **What it says about the three answers.** The first group is the one the shortened loop addresses, and it matches answer 3 ("if it speeds up testing"). Answer 2 is outside the audience: Runnir works with GitHub Actions only. Answer 1 ("the agent fixes the pipeline itself") is neither confirmed nor refuted: the research has no row about agents except one from r/vibecoding about a storage limit. The sample is biased: people who ask for help in public are the ones working by hand, and those whose agent already fixes the CI are not writing in Discussions. So the research does not show that agents solved the problem; it cannot see them.
- **Recipients.** Authors of open `nektos/act` issues and r/devops posts about testing workflows by pushing, and people asking about manual dispatch inputs. Pick those with an open question that a local run or a dispatch form answers, and say in the message that the check runs before the push and that an agent can start it through MCP.
- **Not checked.** The share of agent-driven developers among people who use Actions, and Reddit and Stack Overflow beyond what is already in the database.

## Open questions

- Does a developer who already works with an agent see the local run and MCP as something they lack, or does the agent's own CI loop feel good enough? Only someone who has tried a local run can answer.
- Which message text did these three answer? It is not recorded here; keep the text next to the answers from the next round.
