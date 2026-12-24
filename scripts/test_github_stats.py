import unittest
from unittest.mock import patch

import github_stats as stats


def repository(name, stars, **flags):
    return dict(
        {"full_name": name, "stargazers_count": stars, "archived": False,
         "private": False, "fork": False},
        **flags,
    )


class ProfileTest(unittest.TestCase):
    def test_public_repos_ranked_by_stars(self):
        rows = stats.ranked([
            repository("me/fork", 600, fork=True),
            repository("me/secret", 500, private=True),
            repository("me/old", 400, archived=True),
            repository("me/z", 1), repository("me/b", 5),
            repository("me/a", 5), repository("me/c", 9),
        ])
        self.assertEqual([row["repo"] for row in rows], ["me/c", "me/a", "me/b"])

    def test_count_authored_commits_not_pull_requests(self):
        def api(path, **params):
            if path == "search/repositories":
                return {"items": [repository("me/mine", 6)]}
            if path == "search/issues":
                name = "team/one" if params["page"] == 1 else "team/two"
                pr = {"repository_url": f"https://api.github.com/repos/{name}"}
                return {"items": [pr] * (100 if params["page"] == 1 else 1)}
            if path == "search/commits":
                self.assertIn("author:me repo:team/", params["q"])
                return {"total_count": 34}
            return repository(path.removeprefix("repos/"), 55)

        with patch.object(stats, "api", side_effect=api):
            data = stats.profile("me")
        self.assertEqual(data["personal"], [{"repo": "me/mine", "stars": 6}])
        self.assertEqual([r["commits"] for r in data["contributions"]], [34, 34])

    def test_no_fake_counts_on_partial_results(self):
        with patch.object(stats.subprocess, "check_output", return_value=b'{"incomplete_results": true}'):
            with self.assertRaises(ValueError):
                stats.api("search/commits")


if __name__ == "__main__":
    unittest.main()
