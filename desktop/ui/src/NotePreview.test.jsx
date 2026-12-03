import { render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import NotePreview from "./NotePreview.jsx";

it("视频历史仅呈现记录的内容，不标为图文", () => {
  render(<NotePreview title="早餐制作过程" publicationType="video" />);
  expect(screen.getByText("视频 · 历史")).toBeVisible();
  expect(screen.queryByText("图文")).not.toBeInTheDocument();
});

it("同时呈现两篇独立的只读笔记，长文无图时直接显示文字", () => {
  const api = vi.fn();
  render(<>
    <NotePreview title="长文标题" content={"第一段\n第二段"} tags={["早餐", "#随笔"]} accountName="账号甲" publicationType="long_text" images={[]} api={api} caption="历史执行" />
    <NotePreview title="图文标题" content="另一篇笔记" accountName="账号乙" publicationType="image" imageDataURLs={["data:image/webp;base64,AA=="]} api={api} />
  </>);
  const [text, photo] = screen.getAllByRole("figure", { name: "只读笔记预览" });
  expect(within(text).getByText("第一段 第二段")).toBeVisible();
  expect(text).toHaveTextContent("#早餐 #随笔");
  expect(text).toHaveTextContent("账号甲");
  expect(text).toHaveTextContent("实际文字排版以小红书为准");
  expect(within(text).queryByRole("img")).not.toBeInTheDocument();
  expect(text).not.toHaveTextContent("把生活的灵感");
  expect(text).not.toHaveTextContent("排版占位");
  expect(within(photo).getByRole("img")).toHaveAttribute("src", "data:image/webp;base64,AA==");
  expect(api).not.toHaveBeenCalled();
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
});
