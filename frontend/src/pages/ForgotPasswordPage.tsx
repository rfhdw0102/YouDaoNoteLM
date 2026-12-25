import { useState } from 'react';
import { useNavigate, Link } from 'react-router-dom';
import { motion } from 'framer-motion';
import { Mail, Lock, Shield, AlertTriangle, CheckCircle2 } from 'lucide-react';
import { useAuthStore } from '../stores/useAuthStore';
import { getErrorMessage } from '../utils/error';
import Button from '../components/ui/Button';
import Input from '../components/ui/Input';

export default function ForgotPasswordPage() {
  const navigate = useNavigate();
  const { sendCode, resetPassword } = useAuthStore();
  const [step, setStep] = useState<'email' | 'code' | 'done'>('email');
  const [email, setEmail] = useState('');
  const [code, setCode] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [sendingCode, setSendingCode] = useState(false);
  const [error, setError] = useState('');
  const [countdown, setCountdown] = useState(0);

  const handleSendCode = async () => {
    if (!email || countdown > 0) return;
    setError('');
    setSendingCode(true);
    try {
      const retryAfter = await sendCode(email, 'reset');
      setStep('code');
      setCountdown(retryAfter || 60);
      const timer = setInterval(() => {
        setCountdown((prev) => {
          if (prev <= 1) { clearInterval(timer); return 0; }
          return prev - 1;
        });
      }, 1000);
    } catch (err) {
      setError(getErrorMessage(err, '发送验证码失败'));
    } finally {
      setSendingCode(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!code || !password || !confirmPassword) {
      setError('请填写所有必填项');
      return;
    }
    if (password !== confirmPassword) {
      setError('两次密码输入不一致');
      return;
    }
    if (password.length < 8) {
      setError('密码长度至少 8 位');
      return;
    }
    setLoading(true);
    setError('');
    try {
      await resetPassword(email, code, password, confirmPassword);
      setStep('done');
    } catch (err) {
      setError(getErrorMessage(err, '重置失败，请重试'));
    } finally {
      setLoading(false);
    }
  };

  if (step === 'done') {
    return (
      <div className="text-center py-4">
        <motion.div initial={{ scale: 0 }} animate={{ scale: 1 }}
          className="w-16 h-16 mx-auto mb-4 rounded-[18px] bg-rd-success-soft flex items-center justify-center">
          <CheckCircle2 size={30} className="text-rd-success" />
        </motion.div>
        <h3 className="font-display text-lg font-semibold text-rd-ink mb-2">密码重置成功</h3>
        <p className="text-sm text-rd-muted mb-6">您的密码已重置，请使用新密码登录</p>
        <Button onClick={() => navigate('/login')} className="w-full" size="lg">前往登录</Button>
      </div>
    );
  }

  return (
    <div>
      <h2 className="font-display text-[25px] tracking-[-0.02em] font-bold text-rd-ink mb-1">找回密码</h2>
      <p className="text-[13px] text-rd-muted mb-5">
        {step === 'email' ? '输入您的注册邮箱，获取重置验证码' : '输入验证码和新密码'}
      </p>

      {step === 'email' ? (
        <div className="space-y-4">
          <Input label="邮箱" type="email" placeholder="you@example.com" icon={<Mail size={16} />}
            className="auth-input"
            autoComplete="email"
            value={email} onChange={(e) => setEmail(e.target.value)} />
          {error && (
            <p role="alert" className="flex items-start gap-2 text-xs text-rd-danger bg-rd-danger-soft px-3 py-2 rounded-[9px] border border-rd-danger/25">
              <AlertTriangle size={14} className="mt-0.5 flex-shrink-0" /><span>{error}</span>
            </p>
          )}
          <Button onClick={handleSendCode} className="w-full" size="lg" disabled={!email} loading={sendingCode}>
            发送验证码
          </Button>
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="flex gap-2 items-start">
            <div className="flex-1 min-w-0">
              <Input label="验证码" placeholder="6 位验证码" icon={<Shield size={16} />}
                className="auth-input"
                autoComplete="one-time-code"
                value={code} onChange={(e) => setCode(e.target.value)} />
            </div>
            <div className="flex items-end h-10 mt-[22px]">
              <Button type="button" variant="secondary" onClick={handleSendCode}
                disabled={countdown > 0} loading={sendingCode} className="h-10 whitespace-nowrap">
                {countdown > 0 ? `${countdown}s` : '重新发送'}
              </Button>
            </div>
          </div>
          <Input label="新密码" type="password" placeholder="至少 8 位" icon={<Lock size={16} />}
            className="auth-input auth-input-password"
            autoComplete="new-password"
            value={password} onChange={(e) => setPassword(e.target.value)} />
          <Input label="确认新密码" type="password" placeholder="再次输入密码" icon={<Lock size={16} />}
            className="auth-input auth-input-password"
            autoComplete="new-password"
            value={confirmPassword} onChange={(e) => setConfirmPassword(e.target.value)} />
          {error && (
            <p role="alert" className="flex items-start gap-2 text-xs text-rd-danger bg-rd-danger-soft px-3 py-2 rounded-[9px] border border-rd-danger/25">
              <AlertTriangle size={14} className="mt-0.5 flex-shrink-0" /><span>{error}</span>
            </p>
          )}
          <Button type="submit" className="w-full" size="lg" loading={loading}>重置密码</Button>
        </form>
      )}

      <p className="text-center text-xs text-rd-muted mt-5">
        <Link to="/login" className="text-rd-blue font-semibold hover:underline transition-colors">返回登录</Link>
      </p>
    </div>
  );
}
