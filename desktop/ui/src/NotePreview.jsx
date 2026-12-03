import { useState } from "react";
import { StoredImage } from "./components.jsx";
import "./note-preview.css";

function StoredCover({ images, api, token, accountId }) {
  const [index, setIndex] = useState(0);
  return (
    <div className="preview-cover">
      <StoredImage key={images[index]} id={images[index]} api={api} token={token} accountId={accountId}
        alt={`笔记配图 ${index + 1}`} figureClassName="note-preview-image" />
      {images.length > 1 && <div className="cover-controls">
        <button type="button" aria-label="预览上一张配图" onClick={() => setIndex((index + images.length - 1) % images.length)}>‹</button>
        <span aria-live="polite">{index + 1} / {images.length}</span>
        <button type="button" aria-label="预览下一张配图" onClick={() => setIndex((index + 1) % images.length)}>›</button>
      </div>}
    </div>
  );
}

export default function NotePreview({ title, content, tags, accountName, publicationType, images, api, token, accountId, imageDataURL, caption, placeholder = false }) {
  const longText = publicationType === "long_text";
  const memoryImage = /^data:image\/(?:png|jpeg|webp|gif);base64,/i.test(imageDataURL || "");
  return (
    <figure className="note-preview" aria-label="只读笔记预览">
      <div className="phone">
        <div className="phone-header">
          <span aria-hidden="true">‹</span><span className="avatar" aria-hidden="true">薯</span>
          <span className="note-preview-author">{accountName || "发布账号"}</span>
          <span className="preview-follow">{publicationType === "video" ? "视频 · 历史" : longText ? "长文" : "图文"}</span>
        </div>
        {memoryImage ? <div className="preview-cover"><img src={imageDataURL} alt="试写配图" /></div>
          : images?.length > 0 && api && accountId ? <StoredCover key={JSON.stringify([token, accountId, images])} {...{ images, api, token, accountId }} />
          : placeholder && <div className="preview-cover"><div className="preview-placeholder">
            <span>把生活的灵感<br />装进一篇笔记</span>
            <small>{longText ? "长文试写不生成封面" : "试写后，这里会显示笔记封面"}</small>
          </div></div>}
        <div className="preview-body">
          {(title || placeholder) && <h3>{title || "你的下一篇好笔记"}</h3>}
          {(content || placeholder) && <p>{content || "写下计划提示词，点「试写一篇」，在这里看笔记会是什么样子。"}</p>}
          {tags?.length > 0 && <p className="preview-tags">{tags.map((tag) => `#${tag.replace(/^#+/, "")}`).join(" ")}</p>}
          {caption && <div className="preview-date">{caption}</div>}
        </div>
        <div className="phone-footer" aria-hidden="true"><span>说点什么…</span><span>♡　☆　♧</span></div>
      </div>
      <figcaption className="preview-disclaimer">{longText ? "长文内容预览，实际文字排版以小红书为准。" : "预览仅供排版参考，实际展示以小红书为准。"}</figcaption>
    </figure>
  );
}
