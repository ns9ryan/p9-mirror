# 查看帮助
make help

# 检查 RPC
make ping ADDR=192.168.10.220:39005

# 准备 5000 个钱包
make prepare ADDR=192.168.10.220:39005 WALLETS=5000

# 多钱包并发测试
make multi-wallet ADDR=192.168.10.220:39005 WALLETS=5000 CONCURRENCY=500 AMOUNT=100

# 执行测试
make test