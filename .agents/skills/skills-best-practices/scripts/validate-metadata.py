import argparse
import re
import sys


def validate_metadata(name: str, description: str) -> None:
    errors: list[str] = []
    if not 1 <= len(name) <= 64:
        errors.append(f"NAME ERROR: Expected 1-64 characters, got {len(name)}.")
    elif not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", name):
        errors.append(
            "NAME ERROR: Use lowercase letters and digits separated by single hyphens."
        )

    if len(description) > 1024:
        errors.append(
            f"DESCRIPTION ERROR: Description is {len(description)} characters. "
            "Must be 1,024 characters or fewer."
        )
    elif not description.strip():
        errors.append("DESCRIPTION ERROR: Provide a non-blank skill description.")
    else:
        pronouns = {"i", "me", "my", "we", "our", "you", "your"}
        matches = pronouns.intersection(re.findall(r"\w+", description.lower()))
        if matches:
            errors.append(
                "STYLE WARNING: Description contains first/second person terms: "
                f"{', '.join(sorted(matches))}. Use third-person phrasing."
            )

    if errors:
        print("\n".join(errors), file=sys.stderr)
        sys.exit(1)
    print("SUCCESS: Metadata is valid and optimized for discovery.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(
        description="Validate skill metadata name and description"
    )
    parser.add_argument(
        "--name", required=True, help="Skill name (lowercase, hyphen-separated)"
    )
    parser.add_argument("--description", required=True, help="Non-blank skill description")
    args = parser.parse_args()
    validate_metadata(args.name, args.description)
