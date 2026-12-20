Lokal geliştirme (tag atmadan test ederken):
go.work aktif olduğu sürece kardeş repolarda yaptığın değişiklikleri .reta doğrudan görür; go.mod'a dokunman gerekmez.

Yayınlama (CI ve diğer kullanıcılar yeni sürümü alsın diye):
İlgili library reposunda commit + push yap ve yeni versiyon tag'i bas:

Bash
git tag v0.2.1
git push origin main --tags

.reta dizininde GOWORK=off ile sürümü yükselt ve go.sum'ı güncelle (go.work devredeyken tidy lokal dizini baz alabileceği için GOWORK=off kritik):

Bash
GOWORK=off go get github.com/eraygdev/reta-apply@v0.2.1
GOWORK=off go mod tidy

(Tag henüz proxy.golang.org önbelleğine düşmediyse GOPROXY=direct GOWORK=off go get ... kullanabilirsin.)
CI ile birebir aynı ortamda doğrula:

Bash
GOWORK=off go test ./...
GOWORK=off make check

Güncellenen go.mod ve go.sum'ı commit + push et.