import tempfile
import unittest
import zipfile
from pathlib import Path

from citations import citation_rows, lookup


class CitationTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name)
        self.instruction = self.root / "instruction.md"
        self.instruction.write_text("Primary delivery\n" + "x"*500 + "\nPrimary delivery\nOnly for final designs.\n")
        self.ref = dict(source="instruction.md", locator="line:3", quote="Primary delivery",
                        claims=["/task_summary"])
        self.report = dict(task_summary="Primary delivery", objectives=[], constraints=[],
                           deliverables=[], open_issues=[], task_plan=[], notes=[], file_catalog={"files":[]})

    def test_located_occurrence_and_fresh_read(self):
        row, = citation_rows(self.root, self.report, [self.ref])
        self.assertIn("Only for final designs.", row["context"])
        self.instruction.write_text("Primary delivery\nchanged\nremoved\n")
        row, = citation_rows(self.root, self.report, [self.ref], review=True)
        self.assertIn("lookup_error", row)
        with self.assertRaisesRegex(ValueError, "verbatim"):
            citation_rows(self.root, self.report, [self.ref])

    def test_missing_coverage_and_invalid_location(self):
        self.report["constraints"].append({"requirement":"Unsupported condition"})
        with self.assertRaisesRegex(ValueError, "/constraints/0"):
            citation_rows(self.root, self.report, [self.ref])
        for key, value in [("source", "/outside.txt"), ("locator", "line:9"), ("quote", "paraphrase")]:
            with self.subTest(key=key), self.assertRaises(ValueError):
                lookup(self.root, set(), dict(self.ref, **{key:value}))

    def test_docx_table_paragraph(self):
        doc = self.root / "design.docx"
        body = ('<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">'
                '<w:body><w:p><w:r><w:t>Heading</w:t></w:r></w:p><w:tbl><w:tr><w:tc>'
                '<w:p><w:r><w:t>Exceptions apply</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>')
        with zipfile.ZipFile(doc, "w") as f:
            f.writestr("word/document.xml", body)
        context = lookup(self.root, {str(doc)}, dict(source=str(doc), locator="paragraph:2", quote="Exceptions apply"))
        self.assertIn("Heading", context)

    def test_secondary_search_returns_reproducible_other_source(self):
        from citations import search_evidence
        archive = self.root / "details.zip"
        member = str(archive) + "!spec.md"
        with zipfile.ZipFile(archive, "w") as f:
            f.writestr("spec.md", "Heading\nMinimum end offset 10 mm\n")
        self.report["file_catalog"]["files"] = [{"path":member}, {"path":str(self.root/"layout.dxf")}]
        result = search_evidence(self.root, self.report, self.ref, "end offset")
        hit, = result["candidates"]
        self.assertEqual((hit["source"], hit["locator"]), (member, "line:2"))
        self.assertIn("10 mm", lookup(self.root, {member}, hit))
        self.assertEqual(sum(result["skipped_sources_by_reason"].values()), 1)
