# Releasing Arbor

A release is a tag on main with ready-made programs attached to it. The README's install line picks the right program for a computer, checks it and puts it in place, so nobody needs Go. Homebrew installs the same programs through a "tap", the repository `michaelnkr808/homebrew-tap`, whose one recipe names the version and the checksums.

You need push access to both repositories and a signed-in `gh`. Below, VERSION is the number only, such as `0.2.0` (its tag is `v0.2.0`), and FOLDER is a new or empty folder outside the repository.

## The steps

Steps 3, 4 and 6 are public the moment you do them.

1. Make sure main is green: every check on its newest commit passed, the macOS ones too, which run only on main. Then get that commit: `git switch main` and `git pull --ff-only`.
2. Run `scripts/break-check.sh`. It breaks Arbor on purpose in a scratch copy, one promise at a time, and must end with "every break was caught". Then run `scripts/release-check.sh VERSION --out FOLDER`. It must end with READY. If one of them doesn't, stop and fix that first. The second builds from a clean copy of the commit, checks the programs, puts five files in FOLDER (four archives, for macOS and Linux on ARM and Intel/AMD, and `SHA256SUMS`), and prints the Homebrew recipe and the next commands with the commit filled in.
3. Tag the commit the script names after READY, and push the tag:

   ```
   git tag -a vVERSION COMMIT -m "Arbor VERSION"
   git push origin vVERSION
   ```

4. Make the release with all five files at once. NOTES is a file with the text for the release page.

   ```
   gh release create vVERSION --repo michaelnkr808/arbor --verify-tag --title "Arbor VERSION" --notes-file NOTES FOLDER/*
   ```

   From this moment the install line gives people this release. Never make a release without its files to add them later: until they are there, the installer finds nothing to download.
5. Try the install line from the README, on a Mac and on Linux if you can. Then `arbor --version` must print `arbor VERSION`, and `arbor` in a git repository must open Home (`q` leaves).
6. In a clone of the tap, replace `Formula/arbor.rb` with the recipe step 2 printed, commit and push. This comes after the release, because the recipe downloads its archives.
7. Try it: `brew update`, then `brew install michaelnkr808/tap/arbor` (or `brew upgrade arbor`). `"$(brew --prefix)/bin/arbor" --version` must print `arbor VERSION`. Plain `arbor` may be the copy from step 5.

Don't rename the archives: the installer, the recipe and Arbor's own update look for them by name.

## Taking a bad release back

The fix is always the next number. Never move a tag or use it again: Go's module proxy keeps every version it has seen, so a moved tag leaves people with two different programs under one number. Never replace an archive on a release either: someone may have the old one, and the checksums would no longer tell the two apart.

1. Stop new installs from getting it: `gh release edit vVERSION --repo michaelnkr808/arbor --prerelease`. The install line then gives the newest release before it. Try the line to be sure.
2. Revert the tap to its last good commit and push. Marking the release does not reach the tap.
3. Say on the release's page that it is withdrawn.
4. Fix the problem and release the next number soon. Until then `go install ...@latest` still gives people the bad version, because it follows tags.

Someone who has the bad version and doesn't want to wait can run the install line again, or, with Homebrew, `brew update`, `brew uninstall arbor` and `brew install michaelnkr808/tap/arbor`.
