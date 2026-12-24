"""Build the two public GitHub lists for /resume/ without any browser requests."""

import json
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SNAPSHOT = ROOT / "templates" / "github.json"
LIMIT = 3


def api(path, **params):
    args = ["gh", "api", "--method", "GET", path]
    for name, value in params.items():
        args.extend(["-f", f"{name}={value}"])
    data = json.loads(subprocess.check_output(args, timeout=30))
    if data.get("incomplete_results"):
        raise ValueError(f"incomplete response from {path}")
    return data


def ranked(repos):
    public = [
        {"repo": r["full_name"], "stars": r["stargazers_count"]}
        for r in repos
        if not (r["private"] or r["archived"] or r["fork"])
    ]
    return sorted(public, key=lambda r: (-r["stars"], r["repo"].lower()))[:LIMIT]


def external_repos(user):
    # The same eligibility rule as the profile README: at least one merged PR.
    query = f"author:{user} type:pr is:merged -user:{user} is:public"
    names = set()
    for page in range(1, 6):
        prs = api("search/issues", q=query, per_page=100, page=page)["items"]
        for pr in prs:
            owner, name = pr["repository_url"].rsplit("/", 2)[-2:]
            if owner.lower() != user.lower():
                names.add(f"{owner}/{name}")
        if len(prs) < 100:
            break
    return [api(f"repos/{name}") for name in sorted(names)]


def profile(user):
    own = api(
        "search/repositories", q=f"user:{user} is:public fork:false archived:false",
        sort="stars", order="desc", per_page=100,
    )
    personal = ranked(own["items"])
    contributions = ranked(external_repos(user))
    if not personal or not contributions:
        raise ValueError("empty GitHub project list")
    for repo in contributions:
        query = f"author:{user} repo:{repo['repo']}"
        count = api("search/commits", q=query, per_page=1)["total_count"]
        # Never substitute a PR count for a commit count on an API failure.
        if count < 1:
            raise ValueError(f"no commits found for {repo['repo']}")
        repo["commits"] = count
    return {"personal": personal, "contributions": contributions}


if __name__ == "__main__":
    author = json.loads((ROOT / "site.json").read_text(encoding="utf-8"))["author"]
    output = json.dumps(profile(author), indent=2) + "\n"
    SNAPSHOT.write_text(output, encoding="utf-8")
