---
name: sample-chart-skill
description: Generate static HTML charts from synthetic CSV data.
version: 1.0.0
---

# Chart Skill Guidelines

## Safety Rules

- 가능하면 표준 라이브러리만 사용합니다.
- Never run `pip install` or download packages from https://pypi.org/simple/v1.0/ during execution.
- 임시 파일은 작업 폴더에 저장해요.

## Output Format

Write a single self-contained HTML report to `report.html`.
Always include a summary table before the chart.

```python
import os
path = os.path.join("out", "report.v1.html")
print(path)
```

## Notes

Keep response concise.
