import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { Calendar, Clock, FileText, RefreshCw, RotateCcw, Trash2 } from 'lucide-react';
import {
  deleteTrashArticles,
  emptyTrash,
  getTrashPosts,
  restoreTrashArticles,
} from '../utils/api';
import { toast } from '../utils/toast';
import type { TrashPost } from '../types';

export default function Trash() {
  const [posts, setPosts] = useState<TrashPost[]>([]);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState<'restore' | 'delete' | 'empty' | null>(null);
  const selectAll = posts.length > 0 && posts.every((post) => selected.has(post.id));

  const loadTrash = useCallback(async () => {
    setLoading(true);
    try {
      const data = await getTrashPosts();
      const items = Array.isArray(data.posts) ? data.posts : [];
      setPosts(items);
      const ids = new Set(items.map((post) => post.id));
      setSelected((previous) => new Set(Array.from(previous).filter((id) => ids.has(id))));
    } catch (error) {
      toast(error instanceof Error ? `回收站加载失败：${error.message}` : '回收站加载失败');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    (async () => {
      await loadTrash();
    })();
  }, [loadTrash]);

  function toggle(id: string) {
    setSelected((previous) => {
      const next = new Set(previous);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  function toggleAll() {
    setSelected(selectAll ? new Set() : new Set(posts.map((post) => post.id)));
  }

  async function restore(ids: string[]) {
    if (ids.length === 0 || busy) return;
    setBusy('restore');
    try {
      const result = await restoreTrashArticles(ids);
      const count = result.restored_count ?? 0;
      toast(result.success
        ? `已恢复 ${count} 篇文章`
        : `恢复完成：${count} 篇成功，${result.failed_count} 篇失败`);
      const failed = result.results?.filter((item) => !item.success).map((item) => item.id) ?? [];
      setSelected(new Set(failed));
      await loadTrash();
    } catch (error) {
      toast(error instanceof Error ? `恢复失败：${error.message}` : '恢复失败');
    } finally {
      setBusy(null);
    }
  }

  async function remove(ids: string[]) {
    if (ids.length === 0 || busy) return;
    if (!window.confirm(`确定要彻底删除选中的 ${ids.length} 篇文章吗？此操作无法撤销。`)) return;
    setBusy('delete');
    try {
      const result = await deleteTrashArticles(ids);
      const count = result.deleted_count ?? 0;
      toast(result.success
        ? `已彻底删除 ${count} 篇文章`
        : `彻底删除完成：${count} 篇成功，${result.failed_count} 篇失败`);
      const failed = result.results?.filter((item) => !item.success).map((item) => item.id) ?? [];
      setSelected(new Set(failed));
      await loadTrash();
    } catch (error) {
      toast(error instanceof Error ? `彻底删除失败：${error.message}` : '彻底删除失败');
    } finally {
      setBusy(null);
    }
  }

  async function clearTrash() {
    if (posts.length === 0 || busy) return;
    if (!window.confirm(`确定要清空回收站吗？其中的 ${posts.length} 篇文章将被彻底删除，此操作无法撤销。`)) return;
    setBusy('empty');
    try {
      const result = await emptyTrash();
      const count = result.deleted_count ?? 0;
      toast(result.success ? '回收站已清空' : `已删除 ${count} 篇，${result.failed_count} 篇失败`);
      setSelected(new Set());
      await loadTrash();
    } catch (error) {
      toast(error instanceof Error ? `清空失败：${error.message}` : '清空失败');
    } finally {
      setBusy(null);
    }
  }

  return (
    <div>
      <div className="page-head flex items-start justify-between flex-wrap gap-3">
        <div>
          <h1 className="m-0 text-[22px] font-semibold tracking-[-0.02em]">文章回收站</h1>
          <p className="mt-1.5 mb-0 text-sm text-[#71717a]">恢复文章会将其移回原路径，彻底删除后无法恢复。</p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={loadTrash} disabled={loading || busy !== null} className="btn btn-ghost">
            <RefreshCw className={`w-4 h-4 ${loading ? 'animate-spin' : ''}`} />
            刷新
          </button>
          <Link to="/posts" className="btn btn-primary">
            <FileText className="w-4 h-4" />
            返回文章管理
          </Link>
        </div>
      </div>

      <div className="mt-6 rounded-[10px] border border-[#e4e4e7] bg-white">
        {loading ? (
          <div className="p-12 text-center">
            <div className="inline-block animate-spin rounded-full h-12 w-12 border-b-2 border-blue-600" />
            <p className="mt-4 text-[#52525b]">加载中...</p>
          </div>
        ) : (
          <>
            <div className="px-4 py-4 border-b border-[#e4e4e7] sm:px-6 flex items-center justify-between flex-wrap gap-3">
              <h3 className="m-0 text-lg font-medium">共 {posts.length} 篇文章</h3>
              <button
                onClick={clearTrash}
                disabled={posts.length === 0 || busy !== null}
                className="btn btn-danger"
              >
                <Trash2 className="w-4 h-4" />
                {busy === 'empty' ? '正在清空...' : '清空回收站'}
              </button>
            </div>

            {posts.length > 0 && (
              <div className="flex items-center gap-4 px-4 py-3 border-b border-[#e4e4e7] sm:px-6 flex-wrap">
                <div className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    id="trash-select-all"
                    checked={selectAll}
                    onChange={toggleAll}
                    className="h-5 w-5 border-[#e4e4e7] rounded text-blue-600 focus:ring-2 focus:ring-[#d4d4d8]"
                  />
                  <label htmlFor="trash-select-all" className="text-sm font-medium text-[#3f3f46] cursor-pointer">
                    全选 ({selected.size} / {posts.length})
                  </label>
                </div>
                <button
                  onClick={() => restore(Array.from(selected))}
                  disabled={selected.size === 0 || busy !== null}
                  className="btn btn-primary"
                >
                  <RotateCcw className="w-4 h-4" />
                  {busy === 'restore' ? '正在恢复...' : `恢复 (${selected.size})`}
                </button>
                <button
                  onClick={() => remove(Array.from(selected))}
                  disabled={selected.size === 0 || busy !== null}
                  className="btn btn-danger"
                >
                  <Trash2 className="w-4 h-4" />
                  {busy === 'delete' ? '正在彻底删除...' : `彻底删除 (${selected.size})`}
                </button>
              </div>
            )}

            <div className="divide-y divide-[#e4e4e7]">
              {posts.length === 0 && (
                <div className="p-12 text-center text-[#52525b]">
                  <Trash2 className="w-16 h-16 mb-4 text-[#9ca3a8] mx-auto" />
                  <p>回收站为空</p>
                </div>
              )}
              {posts.map((post) => (
                <div key={post.id} className="p-4 hover:bg-[#f4f4f5] transition-colors sm:p-6">
                  <div className="flex items-start gap-4">
                    <input
                      type="checkbox"
                      aria-label={`选择 ${post.title}`}
                      checked={selected.has(post.id)}
                      onChange={() => toggle(post.id)}
                      className="mt-1 h-5 w-5 flex-none border-[#e4e4e7] rounded text-blue-600 focus:ring-2 focus:ring-[#d4d4d8]"
                    />
                    <div className="flex-1 min-w-0">
                      <h4 className="mt-0 text-lg font-medium text-zinc-900 mb-2">{post.title || '无标题文章'}</h4>
                      <p className="text-[#52525b] text-sm mb-3 line-clamp-2">{post.description || post.excerpt}</p>
                      <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-sm text-[#52525b]">
                        <span className="flex items-center text-red-600">
                          <Clock className="w-4 h-4 mr-1" />
                          删除于 {post.deleted_at}
                        </span>
                        {post.date && (
                          <span className="flex items-center">
                            <Calendar className="w-4 h-4 mr-1" />
                            发布日期 {post.date}
                          </span>
                        )}
                      </div>
                      <p className="mt-2 mb-0 text-xs text-[#9ca3a8] break-all">原路径：{post.path}</p>
                    </div>
                    <div className="flex flex-none items-center gap-2 flex-wrap justify-end">
                      <button
                        onClick={() => restore([post.id])}
                        disabled={busy !== null}
                        className="btn btn-ghost btn-sm"
                      >
                        <RotateCcw className="w-4 h-4" />
                        恢复
                      </button>
                      <button
                        onClick={() => remove([post.id])}
                        disabled={busy !== null}
                        className="btn btn-danger btn-sm"
                      >
                        <Trash2 className="w-4 h-4" />
                        彻底删除
                      </button>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          </>
        )}
      </div>
    </div>
  );
}
