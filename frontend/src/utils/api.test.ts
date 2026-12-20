import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, post } from './api';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('API 错误响应', () => {
  it('保留批量发布 400 响应中的逐篇结果', async () => {
    const payload = {
      success: false,
      results: [{ file_path: 'post/live.md', success: false, message: '文章已经发布' }],
    };
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify(payload), {
      status: 400,
      statusText: 'Bad Request',
      headers: { 'Content-Type': 'application/json' },
    })));

    const request = post('/api/article/publish/bulk', { file_paths: ['post/live.md'] });

    await expect(request).rejects.toBeInstanceOf(ApiError);
    await expect(request).rejects.toMatchObject({
      status: 400,
      message: 'HTTP 400: Bad Request',
      data: payload,
    });
  });

  it('优先展示后端 error 字段中的错误详情', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({
      success: false,
      error: '缺少 file_path 参数',
    }), { status: 400, statusText: 'Bad Request' })));

    await expect(post('/api/article/publish')).rejects.toMatchObject({
      message: '缺少 file_path 参数',
      status: 400,
    });
  });
});
