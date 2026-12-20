import { ApiError } from './api';
import type { Post } from '../types';

export function canBulkPublish(post: Pick<Post, 'status'>): boolean {
  return post.status?.is_draft !== false;
}

export interface BulkPublishItem {
  file_path: string;
  success: boolean;
  message?: string | null;
}

export interface BulkPublishResult {
  success: boolean;
  results?: BulkPublishItem[];
  message?: string;
  error?: string;
  commit_hash?: string;
  commit_error?: string;
}

export function bulkPublishResultFromError(error: unknown): BulkPublishResult | null {
  if (!(error instanceof ApiError) || !error.data || typeof error.data !== 'object') return null;
  const data = error.data as BulkPublishResult;
  return Array.isArray(data.results) ? data : null;
}

export function formatBulkPublishMessage(result: BulkPublishResult, totalCount: number): string {
  const results = result.results ?? [];
  const successCount = results.filter((item) => item.success).length;
  const failedItems = results.filter((item) => !item.success);
  const summary = `${failedItems.length > 0 && successCount === 0 ? '批量发布失败' : '批量发布完成'}：${successCount}/${totalCount} 成功`;
  const details = failedItems
    .slice(0, 3)
    .map((item) => `${item.file_path}: ${item.message || '未知错误'}`)
    .join('；');
  const remaining = failedItems.length > 3 ? `；另有 ${failedItems.length - 3} 篇失败` : '';
  const commitError = result.commit_error ? `；本地提交失败：${result.commit_error}` : '';
  return `${summary}${details ? `；${details}` : ''}${remaining}${commitError}`;
}
