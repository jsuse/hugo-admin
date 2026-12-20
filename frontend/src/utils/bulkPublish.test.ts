import { describe, expect, it } from 'vitest';
import { ApiError } from './api';
import {
  bulkPublishResultFromError,
  canBulkPublish,
  formatBulkPublishMessage,
  type BulkPublishResult,
} from './bulkPublish';

const mixedResult: BulkPublishResult = {
  success: false,
  results: [
    { file_path: 'post/draft.md', success: true, message: null },
    { file_path: 'post/live.md', success: false, message: '文章已经发布' },
  ],
};

describe('批量发布结果', () => {
  it('从 HTTP 400 的结构化异常中恢复全部失败结果', () => {
    const error = new ApiError('HTTP 400: Bad Request', 400, mixedResult);

    expect(bulkPublishResultFromError(error)).toEqual(mixedResult);
    expect(bulkPublishResultFromError(new Error('network error'))).toBeNull();
    expect(bulkPublishResultFromError(new ApiError('Bad Request', 400, { success: false }))).toBeNull();
  });

  it('部分成功时显示成功数量和失败原因', () => {
    expect(formatBulkPublishMessage(mixedResult, 2)).toBe(
      '批量发布完成：1/2 成功；post/live.md: 文章已经发布',
    );
  });

  it('全部失败时明确显示失败，并保留逐篇原因', () => {
    const result: BulkPublishResult = {
      success: false,
      results: [mixedResult.results![1]],
    };

    expect(formatBulkPublishMessage(result, 1)).toBe(
      '批量发布失败：0/1 成功；post/live.md: 文章已经发布',
    );
  });

  it('发布成功后显示本地提交失败原因', () => {
    const result: BulkPublishResult = {
      success: true,
      results: [{ file_path: 'post/draft.md', success: true, message: null }],
      commit_error: '提交失败: 测试错误',
    };

    expect(formatBulkPublishMessage(result, 1)).toBe(
      '批量发布完成：1/1 成功；本地提交失败：提交失败: 测试错误',
    );
  });

  it('失败较多时限制提示长度并给出剩余数量', () => {
    const result: BulkPublishResult = {
      success: false,
      results: Array.from({ length: 5 }, (_, index) => ({
        file_path: `post/${index}.md`,
        success: false,
        message: '文章已经发布',
      })),
    };

    const message = formatBulkPublishMessage(result, 5);
    expect(message).toContain('post/2.md: 文章已经发布');
    expect(message).not.toContain('post/3.md');
    expect(message).toContain('另有 2 篇失败');
  });
});

describe('批量发布选择', () => {
  it('只允许草稿和状态未知的文章', () => {
    expect(canBulkPublish({ status: { is_draft: true } })).toBe(true);
    expect(canBulkPublish({ status: { is_draft: false } })).toBe(false);
    expect(canBulkPublish({})).toBe(true);
  });
});
