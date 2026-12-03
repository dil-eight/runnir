# Landing page status

The "What works today and what is planned?" answer on the Runnir website is built from [landing-status.json](landing-status.json), read at the tag of the release the Download button offers (`raw.githubusercontent.com/dil-eight/runnir/<tag>/docs/product/landing-status.json`). The site does not need a new deploy for a release: it picks the file up within 30 minutes of the release being published.

- `works`: what the build at this tag does, as lower-case phrases that continue "In v0.1.0-alpha.4:". Add an entry in the pull request that adds the feature, so the file always matches the code.
- `planned`: what is still to come, in the same form. An empty list drops the "Still to come" sentence.

A tag without the file, or a file of another shape, makes the site fall back to its built-in text.
