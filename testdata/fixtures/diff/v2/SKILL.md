---
name: sample-chart-skill
description: Generate static HTML charts from synthetic CSV data.
version: 1.1.0
---

# Chart Skill Guidelines

## Output Format

Write a single self-contained HTML report to `report.html`.
Always include a summary table before the chart.

```python
import os
path = os.path.join("out", "report.v1.html")
print(path)
```

## Safety Rules

- 반드시 표준 라이브러리만 사용합니다.
- Never run `pip install` or download packages from https://pypi.org/simple/v1.0/ during execution.
- Fail immediately with a clear error message if required CSV columns are missing instead of guessing values.

## Notes

  Keep response concise.
