import { createSignal, onMount, For } from "solid-js";

interface Comment {
  id: number;
  author: string;
  body: string;
  created_at: string;
}

export default function App() {
  const [comments, setComments] = createSignal<Comment[]>([]);
  const [author, setAuthor] = createSignal("");
  const [body, setBody] = createSignal("");

  const fetchComments = async () => {
    const res = await fetch("/api/comments");
    const data = await res.json();
    setComments(data);
  };

  onMount(fetchComments);

  const submit = async (e: Event) => {
    e.preventDefault();
    await fetch("/api/comments", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ author: author(), body: body() }),
    });
    setAuthor("");
    setBody("");
    await fetchComments();
  };

  return (
    <div class="container">
      <h1>Comments</h1>
      <form onSubmit={submit}>
        <input
          placeholder="Your name"
          value={author()}
          onInput={(e) => setAuthor(e.currentTarget.value)}
          required
        />
        <textarea
          placeholder="Your comment"
          value={body()}
          onInput={(e) => setBody(e.currentTarget.value)}
          required
        />
        <button type="submit">Post Comment</button>
      </form>
      <div class="comments">
        <For each={comments()}>
          {(c) => (
            <div class="comment">
              <strong>{c.author}</strong>
              <p>{c.body}</p>
              <small>{new Date(c.created_at).toLocaleString()}</small>
            </div>
          )}
        </For>
      </div>
    </div>
  );
}
